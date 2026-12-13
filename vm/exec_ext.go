package vm

import (
	"fmt"
	"math"
	"strconv"
	"unicode/utf16"
)

// execExtOp executes extended compiler opcodes (fused local ops, spread/rest,
// iterators, destructuring, optional chaining, regex, and classes).
func (v *Vm) execExtOp(f *Frame, op Op) (Exit, Value, execStatus) {
	switch op.Code {
	case OpLocalStore:
		return v.execLocalStore(f, op)
	case OpAddMulLocals, OpSubMulLocals, OpMulAddLocals, OpMulSubLocals, OpDot2Locals:
		return v.execFusedTriad(f, op)
	case OpGetElemLocalOff:
		arr := v.Stack[f.Base+2+int(op.A)]
		n, errVal := v.toNumber(v.Stack[f.Base+2+int(op.B)])
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		return v.execGetElem(arr, NumValue(n+float64(op.Imm)))
	case OpPrepElemLocalOff:
		arr := v.Stack[f.Base+2+int(op.A)]
		n, errVal := v.toNumber(v.Stack[f.Base+2+int(op.B)])
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(arr)
		v.push(NumValue(n + float64(op.Imm)))
	case OpSetElemLocalOff:
		val := v.pop()
		arr := v.Stack[f.Base+2+int(op.A)]
		n, errVal := v.toNumber(v.Stack[f.Base+2+int(op.B)])
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		if errV, st := v.execSetElem(arr, NumValue(n+float64(op.Imm)), val); st != execContinue {
			return Exit{}, errV, execThrow
		}
		v.push(val)

	// Spread and rest.
	case OpArraySpread:
		src := v.pop()
		arr := v.top()
		if arr.Kind == KindObj {
			items, errVal, isErr := v.collectIterable(src)
			if isErr {
				return Exit{}, errVal, execThrow
			}
			aObj := v.Heap.Get(arr.Obj)
			aObj.Items = append(aObj.Items, items...)
		}
	case OpObjectSpread:
		src := v.pop()
		dst := v.top()
		if dst.Kind == KindObj {
			if errVal, isErr := v.copyEnumerable(dst.Obj, src, nil); isErr {
				return Exit{}, errVal, execThrow
			}
		}
	case OpCallSpread, OpNewSpread:
		argsVal := v.pop()
		var callee, recv Value
		if op.Code == OpCallSpread {
			recv = v.pop()
			callee = v.pop()
		} else {
			callee = v.pop()
		}
		var args []Value
		if argsVal.Kind == KindObj {
			args = append(args, v.Heap.Get(argsVal.Obj).Items...)
		}
		if op.Code == OpNewSpread {
			val, err := v.Construct(callee, args)
			if err != nil {
				return Exit{}, v.errToValue(err), execThrow
			}
			v.push(val)
		} else {
			if !v.IsCallable(callee) {
				return Exit{}, v.notAFunction(), execThrow
			}
			res := v.Call(callee, recv, args)
			if res.IsErr {
				return Exit{}, res.Err, execThrow
			}
			v.push(res.Value)
		}

	// Iterators and for-in / for-of.
	case OpForIn:
		src := v.pop()
		var keys []Value
		if src.Kind == KindObj {
			// Every own key shadows the same key further up the chain, enumerable or not.
			visited := make(map[Atom]bool)
			for cur := src.Obj; cur != NoID; cur = v.Heap.Get(cur).Proto {
				for _, k := range v.OwnPropertyKeys(cur) {
					if visited[k] || v.IsSymbolKey(k) {
						continue
					}
					visited[k] = true
					if s, ok := v.OwnSlot(cur, k); ok && s.Enumerable {
						keys = append(keys, v.StrVal(v.Atoms.Text(k)))
					}
				}
			}
		} else if src.Kind == KindStr {
			for i := range UnitLen(v.Atoms.Get(src.Str)) {
				keys = append(keys, v.StrVal(strconv.Itoa(i)))
			}
		}
		v.push(v.newSliceIter(keys))
	case OpGetIter, OpGetAsyncIter:
		src := v.pop()
		items, errVal, isErr := v.collectIterable(src)
		if isErr {
			return Exit{}, errVal, execThrow
		}
		v.push(v.newSliceIter(items))
	case OpIterNext:
		iterVal := v.pop()
		if iterVal.Kind == KindObj {
			obj := v.Heap.Get(iterVal.Obj)
			idxAtom := v.Atoms.Intern("__idx")
			idx := int(v.getObjProp(iterVal.Obj, idxAtom).Num)
			if idx < len(obj.Items) {
				val := obj.Items[idx]
				v.defineOwn(iterVal.Obj, idxAtom, NumValue(float64(idx+1)), PropHidden)
				v.push(val)
				v.push(BoolValue(true))
				return Exit{}, UndefValue(), execContinue
			}
		}
		v.push(BoolValue(false))
	case OpIterStep:
		resObj := v.pop()
		if resObj.Kind == KindObj {
			done := v.getObjProp(resObj.Obj, v.Names.Done)
			if v.Truthy(done) {
				v.push(BoolValue(false))
			} else {
				v.push(v.getObjProp(resObj.Obj, v.Names.Value))
				v.push(BoolValue(true))
			}
		} else {
			v.push(BoolValue(false))
		}
	case OpIterClose, OpIterCloseQuiet, OpAsyncClose:
		// Iterator local slot is in op.A; nothing is popped from the operand stack.
	case OpIterRest:
		iterVal := v.pop()
		var rest []Value
		if iterVal.Kind == KindObj {
			obj := v.Heap.Get(iterVal.Obj)
			idxAtom := v.Atoms.Intern("__idx")
			idx := int(v.getObjProp(iterVal.Obj, idxAtom).Num)
			if idx < len(obj.Items) {
				rest = append(rest, obj.Items[idx:]...)
				v.defineOwn(iterVal.Obj, idxAtom, NumValue(float64(len(obj.Items))), PropHidden)
			}
		}
		v.push(v.NewArray(rest))

	// Destructuring.
	case OpDestructElem:
		iterVal := v.top()
		val := UndefValue()
		if iterVal.Kind == KindObj {
			obj := v.Heap.Get(iterVal.Obj)
			idxAtom := v.Atoms.Intern("__idx")
			idx := int(v.getObjProp(iterVal.Obj, idxAtom).Num)
			if idx < len(obj.Items) {
				val = obj.Items[idx]
				v.defineOwn(iterVal.Obj, idxAtom, NumValue(float64(idx+1)), PropHidden)
			}
		}
		v.push(val)
	case OpDestructProp:
		src := v.top()
		return v.execGetProp(f, src, Atom(op.A), -1)
	case OpObjRest:
		exclVal := v.pop()
		src := v.pop()
		excl := make(map[Atom]bool)
		if exclVal.Kind == KindObj {
			for _, el := range v.Heap.Get(exclVal.Obj).Items {
				a, errVal := v.propKey(el)
				if errVal != nil {
					return Exit{}, *errVal, execThrow
				}
				excl[a] = true
			}
		}
		out := v.NewObject()
		if errVal, isErr := v.copyEnumerable(out, src, excl); isErr {
			return Exit{}, errVal, execThrow
		}
		v.push(ObjValue(out))

	// Optional chaining, coercion, and property helpers.
	case OpOptChain:
		top := v.top()
		if top.Kind == KindNull || top.Kind == KindUndef {
			v.pop()
			v.push(UndefValue())
			if op.A > 0 {
				f.PC = int(op.A)
			} else if f.PC < len(f.Func.Code) {
				f.PC++
			}
		}
	case OpOptCall:
		top := v.top()
		if top.Kind == KindNull || top.Kind == KindUndef {
			v.pop()
			v.pop()
			v.push(UndefValue())
			if op.A > 0 {
				f.PC = int(op.A)
			} else if f.PC < len(f.Func.Code) {
				f.PC++
			}
		}
	case OpGetPropW, OpGetMethod:
		return v.execGetProp(f, v.pop(), Atom(op.A), -1)
	case OpThrowConst:
		return Exit{}, v.TypeError("Assignment to constant variable."), execThrow
	case OpToKey:
		val := v.pop()
		if val.Kind != KindSym {
			s, errVal := v.toStringText(val)
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			val = v.StrVal(s)
		}
		v.push(val)
	case OpToNumeric:
		val := v.pop()
		if val.Kind != KindBigInt {
			n, errVal := v.toNumber(val)
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			val = NumValue(n)
		}
		v.push(val)
	case OpCheckObject, OpRequireCoercible:
		top := v.top()
		if top.Kind == KindNull || top.Kind == KindUndef {
			return Exit{}, v.TypeError("Cannot convert undefined or null to object"), execThrow
		}

	// Regular expressions.
	case OpRegExp:
		pat, _ := v.toStringText(v.Consts[op.A])
		flags, _ := v.toStringText(v.Consts[op.B])
		reObj, errVal, isErr := v.NewRegExp(pat, flags)
		if isErr {
			return Exit{}, errVal, execThrow
		}
		v.push(reObj)

	// Classes and accessors.
	case OpClass:
		ctorVal := v.pop()
		superVal := v.pop()
		if ctorVal.Kind == KindObj {
			protoID := v.NewObject()
			if superVal.Kind == KindObj {
				superProto := v.getObjProp(superVal.Obj, v.Names.Prototype)
				if superProto.Kind == KindObj {
					v.Heap.Get(protoID).Proto = superProto.Obj
				}
				v.Heap.Get(ctorVal.Obj).Proto = superVal.Obj
			}
			v.defineOwn(ctorVal.Obj, v.Names.Prototype, ObjValue(protoID), PropHidden)
			v.defineOwn(protoID, v.Names.Constructor, ctorVal, PropHidden)
			v.push(ctorVal)
		} else {
			v.push(ctorVal)
		}
	case OpCtorReturn:
		ret := v.pop()
		if ret.Kind != KindObj {
			ret = v.Stack[f.Base+1]
		}
		if exit, done := v.finishFrame(ret); done {
			return exit, UndefValue(), execExit
		}
	case OpDefineAccessor:
		fn := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			v.defineAccessorHalf(obj.Obj, Atom(op.A), fn, op.Flags)
		}
	case OpDefineAccessorElem:
		fn := v.pop()
		key := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			a, errVal := v.propKey(key)
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			v.defineAccessorHalf(obj.Obj, a, fn, op.Flags)
		}
	case OpDefineClassField, OpWriteKey:
		val := v.pop()
		key := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			a, errVal := v.propKey(key)
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			v.defineOwn(obj.Obj, a, val, PropDefault)
		}
	case OpNameByKey:
		v.nameByKey(op.A)
	case OpSetFields, OpSetHome, OpInitFields, OpInitStatic, OpSuperBind:
		// Advisory class metadata hooks.
	case OpHome:
		v.push(UndefValue())
	case OpSuperCall:
		n := int(op.A)
		args := make([]Value, n)
		for i := n - 1; i >= 0; i-- {
			args[i] = v.pop()
		}
		callee := v.pop()
		val, err := v.Construct(callee, args)
		if err != nil {
			return Exit{}, v.errToValue(err), execThrow
		}
		v.Stack[f.Base+1] = val
		v.push(val)
	case OpGetSuper:
		thisVal := v.Stack[f.Base+1]
		if thisVal.Kind == KindObj {
			p1 := v.Heap.Get(thisVal.Obj).Proto
			if p1 != NoID {
				p2 := v.Heap.Get(p1).Proto
				if p2 != NoID {
					return v.execGetProp(f, ObjValue(p2), Atom(op.A), -1)
				}
			}
		}
		v.push(UndefValue())
	case OpPutSuper:
		val := v.pop()
		thisVal := v.Stack[f.Base+1]
		if thisVal.Kind == KindObj {
			v.defineOwn(thisVal.Obj, Atom(op.A), val, PropDefault)
		}
		v.push(val)
	default:
		return Exit{}, v.TypeError(fmt.Sprintf("unsupported opcode %d", op.Code)), execThrow
	}
	return Exit{}, UndefValue(), execContinue
}

func (v *Vm) execLocalStore(f *Frame, op Op) (Exit, Value, execStatus) {
	dst := int(op.A & 0xFFFF)
	lhs := int(op.A >> 16)
	aVal := v.Stack[f.Base+2+lhs]
	var out Value
	switch op.Flags {
	case 0: // LocalOpAdd
		bVal := v.Stack[f.Base+2+int(op.B)]
		if aVal.Kind == KindNum && bVal.Kind == KindNum {
			out = NumValue(aVal.Num + bVal.Num)
		} else if aVal.Kind == KindStr && bVal.Kind == KindStr {
			out = Value{Kind: KindStr, Str: v.Atoms.ConcatPair(aVal.Str, bVal.Str)}
		} else {
			sum, thrown := v.addValues(aVal, bVal)
			if thrown != nil {
				return Exit{}, *thrown, execThrow
			}
			out = sum
		}
	case 1: // LocalOpSub
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.operandNumber(v.Stack[f.Base+2+int(op.B)])
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		out = NumValue(na - nb)
	case 2: // LocalOpMul
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.operandNumber(v.Stack[f.Base+2+int(op.B)])
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		out = NumValue(na * nb)
	case 3: // LocalOpDiv
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.operandNumber(v.Stack[f.Base+2+int(op.B)])
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		out = NumValue(na / nb)
	case 4: // LocalOpAddI
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na + float64(int32(op.B)))
	case 5: // LocalOpSubI
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na - float64(int32(op.B)))
	case 6: // LocalOpSubImm
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(float64(int32(op.B)) - na)
	case 7: // LocalOpMulI
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na * float64(int32(op.B)))
	case 8: // LocalOpDivI
		na, errA := v.operandNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na / float64(int32(op.B)))
	case 9: // LocalOpGetElem
		idxSlot := int(op.B & 0xFFFF)
		off := int(op.B >> 16)
		ni, errI := v.toNumber(v.Stack[f.Base+2+idxSlot])
		if errI != nil {
			return Exit{}, *errI, execThrow
		}
		exit, thrown, st := v.execGetElem(aVal, NumValue(ni+float64(off)))
		if st != execContinue {
			return exit, thrown, st
		}
		out = v.pop()
	default:
		out = UndefValue()
	}
	v.Stack[f.Base+2+dst] = out
	return Exit{}, UndefValue(), execContinue
}

func (v *Vm) execFusedTriad(f *Frame, op Op) (Exit, Value, execStatus) {
	a, errA := v.toNumber(v.Stack[f.Base+2+int(op.A)])
	if errA != nil {
		return Exit{}, *errA, execThrow
	}
	b, errB := v.toNumber(v.Stack[f.Base+2+int(op.B)])
	if errB != nil {
		return Exit{}, *errB, execThrow
	}
	c, errC := v.toNumber(v.Stack[f.Base+2+int(op.C)])
	if errC != nil {
		return Exit{}, *errC, execThrow
	}
	switch op.Code {
	case OpAddMulLocals:
		v.push(NumValue(a + b*c))
	case OpSubMulLocals:
		v.push(NumValue(a - b*c))
	case OpMulAddLocals:
		v.push(NumValue(a*b + c))
	case OpMulSubLocals:
		v.push(NumValue(a*b - c))
	case OpDot2Locals:
		v.push(NumValue(math.FMA(a, b, c)))
	}
	return Exit{}, UndefValue(), execContinue
}

// CollectIterable returns the values src yields through the iteration protocol.
func (v *Vm) CollectIterable(src Value) ([]Value, error) {
	items, errVal, isErr := v.collectIterable(src)
	if isErr {
		return nil, v.Throw(errVal)
	}
	return items, nil
}

func (v *Vm) collectIterable(src Value) ([]Value, Value, bool) {
	switch src.Kind {
	case KindObj:
		obj := v.Heap.Get(src.Obj)
		if obj.Kind == ObjArray || len(obj.Items) > 0 {
			out := make([]Value, len(obj.Items))
			copy(out, obj.Items)
			return out, UndefValue(), false
		}
		if obj.Kind == ObjMap && obj.Table != nil {
			out := make([]Value, 0, obj.Table.Live)
			for _, e := range obj.Table.Entries {
				if !e.Deleted {
					out = append(out, v.NewArray([]Value{e.Key, e.Val}))
				}
			}
			return out, UndefValue(), false
		}
		if obj.Kind == ObjSet && obj.Table != nil {
			out := make([]Value, 0, obj.Table.Live)
			for _, e := range obj.Table.Entries {
				if !e.Deleted {
					out = append(out, e.Key)
				}
			}
			return out, UndefValue(), false
		}
		if obj.Kind == ObjMapIter && obj.MapIter != nil && obj.MapIter.Target != NoID {
			target := v.Heap.Get(obj.MapIter.Target)
			var out []Value
			if target.Table != nil {
				for i := obj.MapIter.Pos; i < len(target.Table.Entries); i++ {
					e := target.Table.Entries[i]
					if e.Deleted {
						continue
					}
					switch obj.MapIter.Kind {
					case IterKeys:
						out = append(out, e.Key)
					case IterValues:
						if target.Kind == ObjSet {
							out = append(out, e.Key)
						} else {
							out = append(out, e.Val)
						}
					default:
						if target.Kind == ObjSet {
							out = append(out, v.NewArray([]Value{e.Key, e.Key}))
						} else {
							out = append(out, v.NewArray([]Value{e.Key, e.Val}))
						}
					}
				}
				obj.MapIter.Pos = len(target.Table.Entries)
			}
			return out, UndefValue(), false
		}
		if obj.Kind == ObjBytes && obj.Bytes != nil && obj.Bytes.Store != NoID {
			buf := v.Heap.Get(obj.Bytes.Store).Storage
			end := obj.Bytes.Start + obj.Bytes.Len
			if end > len(buf) {
				end = len(buf)
			}
			if obj.Bytes.Start >= 0 && obj.Bytes.Start <= end {
				out := make([]Value, end-obj.Bytes.Start)
				for i, b := range buf[obj.Bytes.Start:end] {
					out[i] = NumValue(float64(b))
				}
				return out, UndefValue(), false
			}
		}
		if p, ok := obj.Props.Get(v.Atoms.Intern("__items")); ok {
			itemsVal := p.Value
			if p.Getter != nil {
				res := v.Call(*p.Getter, src, nil)
				if res.IsErr {
					return nil, res.Err, true
				}
				itemsVal = res.Value
			}
			if itemsVal.Kind == KindObj {
				itObj := v.Heap.Get(itemsVal.Obj)
				out := make([]Value, len(itObj.Items))
				copy(out, itObj.Items)
				return out, UndefValue(), false
			}
		}
		// Fall back to the ES Symbol.iterator protocol if present on the prototype chain.
		iterMethod := v.getObjProp(src.Obj, SymIterator)
		if v.IsCallable(iterMethod) {
			itRes := v.Call(iterMethod, src, nil)
			if itRes.IsErr {
				return nil, itRes.Err, true
			}
			if itRes.Value.Kind == KindObj {
				nextMethod := v.getObjProp(itRes.Value.Obj, v.Atoms.Intern("next"))
				if v.IsCallable(nextMethod) {
					var out []Value
					for {
						stepRes := v.Call(nextMethod, itRes.Value, nil)
						if stepRes.IsErr {
							return nil, stepRes.Err, true
						}
						if stepRes.Value.Kind != KindObj {
							break
						}
						done := v.getObjProp(stepRes.Value.Obj, v.Atoms.Intern("done"))
						if v.Truthy(done) {
							break
						}
						out = append(out, v.getObjProp(stepRes.Value.Obj, v.Atoms.Intern("value")))
					}
					return out, UndefValue(), false
				}
			}
		}
		return nil, v.TypeError("value is not iterable"), true
	case KindStr:
		s := v.Text(src.Str)
		// Strings iterate by code point; a lone surrogate is its own step.
		var out []Value
		if !HasMark(s) {
			for _, r := range s {
				out = append(out, v.StrVal(string(r)))
			}
			return out, UndefValue(), false
		}
		units := UnitsOf(s)
		for i := 0; i < len(units); i++ {
			n := 1
			if utf16.IsSurrogate(rune(units[i])) && i+1 < len(units) && units[i] < 0xDC00 && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
				n = 2
			}
			out = append(out, v.StrVal(StringFromUnits(units[i:i+n])))
			i += n - 1
		}
		return out, UndefValue(), false
	default:
		return nil, v.TypeError("value is not iterable"), true
	}
}

func (v *Vm) newSliceIter(items []Value) Value {
	proto := v.Realm.ObjectProto
	id := v.Alloc(NewObj(proto, ObjOrdinary))
	v.Heap.Get(id).Items = items
	v.defineOwn(id, v.Atoms.Intern("__idx"), NumValue(0), PropHidden)
	return ObjValue(id)
}

// defineAccessorHalf defines one half of accessor key on object id, as an
// object literal's or class body's get and set do: an existing accessor keeps
// its other half, and any other property is replaced. flags holds
// AccessorSetter and AccessorClass.
func (v *Vm) defineAccessorHalf(id Id, key Atom, fn Value, flags uint8) {
	obj := v.Heap.Get(id)
	attrs := PropDefault &^ PropWritable
	if flags&AccessorClass != 0 {
		attrs = PropConfigurable
	}
	p := Prop{Key: key, Value: UndefValue(), Flags: attrs}
	if old, ok := obj.Props.Get(key); ok && old.IsAccessor() {
		p.Getter, p.Setter = old.Getter, old.Setter
	}
	f := fn
	if flags&AccessorSetter != 0 {
		p.Setter = &f
	} else {
		p.Getter = &f
	}
	if old, ok := obj.Props.Get(key); ok {
		*old = p
	} else {
		obj.Props.PushNew(key, p.Value, attrs)
		np, _ := obj.Props.Get(key)
		*np = p
	}
	v.reshape(obj)
}

func (v *Vm) errToValue(err error) Value {
	if re, ok := err.(*RuntimeError); ok {
		return re.Val
	}
	return v.TypeError(err.Error())
}

// NewRegExp constructs a RegExp object from pattern and flags through
// RegExpFactory. It returns the thrown value and true when the pattern or the
// flags are invalid.
func (v *Vm) NewRegExp(pattern, flags string) (Value, Value, bool) {
	if v.RegExpFactory == nil {
		return UndefValue(), v.SyntaxError("Regular expressions are not available in this runtime."), true
	}
	re, err := v.RegExpFactory(v, pattern, flags)
	if err != nil {
		return UndefValue(), v.ErrorValue(err), true
	}
	return re, UndefValue(), false
}

// AppendProgram appends a compiled Program's constants, BigInts, templates,
// prototypes, and globals onto v without clobbering earlier loaded prototypes
// (for persistent REPL sessions), returning the new program's entry prototype.
func (v *Vm) AppendProgram(vp *Program) *FuncProto {
	constBase := uint32(len(v.Consts))
	protoBase := uint32(len(v.Protos))
	tplBase := uint32(len(v.templates))

	globalRemap := make([]uint32, len(vp.Globals))
	globalIndex := make(map[Atom]uint32, len(v.GlobalNames))
	for i, a := range v.GlobalNames {
		globalIndex[a] = uint32(i)
	}
	for i, a := range vp.Globals {
		if idx, ok := globalIndex[a]; ok {
			globalRemap[i] = idx
			if val, exists := v.GlobalMap[a]; exists {
				v.Globals[idx] = val
			}
			continue
		}
		idx := uint32(len(v.GlobalNames))
		globalIndex[a] = idx
		globalRemap[i] = idx
		v.GlobalNames = append(v.GlobalNames, a)
		if val, exists := v.GlobalMap[a]; exists {
			v.Globals = append(v.Globals, val)
		} else {
			v.Globals = append(v.Globals, UninitValue())
		}
	}

	for _, fp := range vp.Protos {
		usesExtra := false
		for i := range fp.Code {
			op := &fp.Code[i]
			switch op.Code {
			case OpRest, OpArguments:
				usesExtra = true
			case OpConst:
				op.A += constBase
			case OpRegExp:
				op.A += constBase
				op.B += constBase
			case OpClosure:
				op.A += protoBase
			case OpTemplate:
				op.A += tplBase
			case OpGetGlobal, OpSetGlobal, OpTypeofGlobal:
				if int(op.A) < len(globalRemap) {
					op.A = globalRemap[op.A]
				}
			}
		}
		fp.NoExtra = !usesExtra
	}

	v.Consts = append(v.Consts, vp.Consts...)
	for _, bi := range vp.BigInts {
		idx := constBase + bi.Index
		if int(idx) < len(v.Consts) && bi.Value != nil {
			v.Consts[idx] = v.bigVal(bi.Value)
		}
	}
	v.templates = append(v.templates, vp.Templates...)
	v.Protos = append(v.Protos, vp.Protos...)
	return vp.Protos[0]
}

// NewNativeFunc creates a callable native function object bound to Function.prototype.
func (v *Vm) NewNativeFunc(name string, fn func(*Vm, Value, []Value) Res) Value {
	obj := NewObj(v.Realm.FunctionProto, ObjNative)
	obj.Native = &NativeData{
		Name: name,
		Fn: func(vm *Vm, this Value, args []Value, _ Id) Res {
			return fn(vm, this, args)
		},
	}
	return ObjValue(v.Alloc(obj))
}

// copyEnumerable copies the own enumerable properties, symbols last, of src onto
// dst as new data properties, as object spread and object rest do: getters run
// in key order, a string spreads its UTF-16 units, and keys in excl are
// skipped. Null, undefined and other primitives copy nothing.
func (v *Vm) copyEnumerable(dst Id, src Value, excl map[Atom]bool) (Value, bool) {
	switch src.Kind {
	case KindObj:
		// String keys then symbols, each enumerable when reached.
		for _, k := range v.OwnPropertyKeys(src.Obj) {
			if excl[k] {
				continue
			}
			if s, ok := v.OwnSlot(src.Obj, k); !ok || !s.Enumerable {
				continue
			}
			r := v.getProp(src.Obj, k, src)
			if r.IsErr {
				return r.Err, true
			}
			v.defineOwn(dst, k, r.Value, PropDefault)
		}
	case KindStr:
		for i, u := range UnitsOf(v.Atoms.Get(src.Str)) {
			key := v.Atoms.Intern(strconv.Itoa(i))
			if !excl[key] {
				v.defineOwn(dst, key, v.CharStr(u), PropDefault)
			}
		}
	}
	return UndefValue(), false
}

// nameByKey names the closure on top of the stack by the property key under
// it, as psychoscript's name_by_key does: mode 1 prefixes "get ", mode 2
// "set ", and a symbol key shows as "[Symbol.iterator]". A class whose own
// name is an accessor or not a string keeps it.
func (v *Vm) nameByKey(mode uint32) {
	// Only a closure under a converted key is named.
	n := len(v.Stack)
	fn := v.Stack[n-1]
	if fn.Kind != KindObj {
		return
	}
	obj := v.Heap.Get(fn.Obj)
	if obj.Kind != ObjClosure {
		return
	}
	if p, ok := obj.Props.Get(v.Names.Name); ok && (p.IsAccessor() || p.Value.Kind != KindStr) {
		return
	}

	// Show the key and store the name as a read-only, hidden property.
	key := v.Stack[n-2]
	var shown string
	if key.Kind == KindSym {
		shown = "[" + v.Atoms.Text(Atom(key.Sym)) + "]"
	} else {
		shown = v.Text(key.Str)
	}
	switch mode {
	case 1:
		shown = "get " + shown
	case 2:
		shown = "set " + shown
	}
	v.defineOwn(fn.Obj, v.Names.Name, v.StrVal(shown), PropConfigurable)
}
