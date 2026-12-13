package vm

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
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
		if dst.Kind == KindObj && src.Kind == KindObj {
			sObj := v.Heap.Get(src.Obj)
			for _, p := range sObj.Props.List {
				if p.Flags&PropDefault != 0 {
					v.defineOwn(dst.Obj, p.Key, p.Value, PropDefault)
				}
			}
			for i, el := range sObj.Items {
				if el.Kind != KindUninit {
					v.defineOwn(dst.Obj, v.Atoms.Intern(strconv.Itoa(i)), el, PropDefault)
				}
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
			visited := make(map[Atom]bool)
			cur := src.Obj
			for cur != NoID {
				obj := v.Heap.Get(cur)
				for i, el := range obj.Items {
					if el.Kind != KindUninit {
						a := v.Atoms.Intern(strconv.Itoa(i))
						if !visited[a] {
							visited[a] = true
							keys = append(keys, v.StrVal(strconv.Itoa(i)))
						}
					}
				}
				for _, p := range obj.Props.List {
					if p.Flags&PropDefault != 0 && !visited[p.Key] {
						visited[p.Key] = true
						keys = append(keys, v.StrVal(v.Atoms.Text(p.Key)))
					}
				}
				cur = obj.Proto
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
		excl := make(map[string]bool)
		if exclVal.Kind == KindObj {
			for _, el := range v.Heap.Get(exclVal.Obj).Items {
				s, _ := v.toStringText(el)
				excl[s] = true
			}
		}
		out := v.NewObject()
		if src.Kind == KindObj {
			for _, p := range v.Heap.Get(src.Obj).Props.List {
				if p.Flags&PropDefault != 0 && !excl[v.Atoms.Text(p.Key)] {
					v.defineOwn(out, p.Key, p.Value, PropDefault)
				}
			}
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
		reObj, errVal, isErr := v.newRegExpObj(pat, flags)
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
			if op.Flags == 0 {
				v.DefineGetter(obj.Obj, Atom(op.A), fn)
			} else {
				v.defineSetter(obj.Obj, Atom(op.A), fn)
			}
		}
	case OpDefineAccessorElem:
		fn := v.pop()
		key := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			ks, _ := v.toStringText(key)
			atom := v.Atoms.Intern(ks)
			if op.Flags == 0 {
				v.DefineGetter(obj.Obj, atom, fn)
			} else {
				v.defineSetter(obj.Obj, atom, fn)
			}
		}
	case OpDefineClassField, OpWriteKey:
		val := v.pop()
		key := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			ks, _ := v.toStringText(key)
			v.defineOwn(obj.Obj, v.Atoms.Intern(ks), val, PropDefault)
		}
	case OpNameByKey, OpSetFields, OpSetHome, OpInitFields, OpInitStatic, OpSuperBind:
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
		} else if aVal.Kind == KindStr || bVal.Kind == KindStr {
			sa, _ := v.toStringText(aVal)
			sb, _ := v.toStringText(bVal)
			out = v.StrVal(sa + sb)
		} else {
			na, errA := v.toNumber(aVal)
			if errA != nil {
				return Exit{}, *errA, execThrow
			}
			nb, errB := v.toNumber(bVal)
			if errB != nil {
				return Exit{}, *errB, execThrow
			}
			out = NumValue(na + nb)
		}
	case 1: // LocalOpSub
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.toNumber(v.Stack[f.Base+2+int(op.B)])
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		out = NumValue(na - nb)
	case 2: // LocalOpMul
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.toNumber(v.Stack[f.Base+2+int(op.B)])
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		out = NumValue(na * nb)
	case 3: // LocalOpDiv
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.toNumber(v.Stack[f.Base+2+int(op.B)])
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		out = NumValue(na / nb)
	case 4: // LocalOpAddI
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na + float64(int32(op.B)))
	case 5: // LocalOpSubI
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na - float64(int32(op.B)))
	case 6: // LocalOpSubImm
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(float64(int32(op.B)) - na)
	case 7: // LocalOpMulI
		na, errA := v.toNumber(aVal)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		out = NumValue(na * float64(int32(op.B)))
	case 8: // LocalOpDivI
		na, errA := v.toNumber(aVal)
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
		iterMethod := v.getObjProp(src.Obj, v.Atoms.Intern(SymIteratorName))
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
		var out []Value
		for _, r := range s {
			out = append(out, v.StrVal(string(r)))
		}
		return out, UndefValue(), false
	default:
		return nil, v.TypeError("value is not iterable"), true
	}
}

func (v *Vm) newSliceIter(items []Value) Value {
	proto := v.Realm.ObjectProto
	if reCtor, ok := v.GlobalMap[v.Atoms.Intern("RegExp")]; ok && reCtor.Kind == KindObj {
		if rp := v.getObjProp(reCtor.Obj, v.Names.Prototype); rp.Kind == KindObj {
			proto = rp.Obj
		}
	}
	id := v.Alloc(NewObj(proto, ObjOrdinary))
	v.Heap.Get(id).Items = items
	v.defineOwn(id, v.Atoms.Intern("__idx"), NumValue(0), PropHidden)
	return ObjValue(id)
}

func (v *Vm) defineSetter(id Id, key Atom, fn Value) {
	obj := v.Heap.Get(id)
	setter := fn
	if p, ok := obj.Props.Get(key); ok {
		p.Setter = &setter
		return
	}
	obj.Props.Set(key, UndefValue(), PropDefault)
	if p, ok := obj.Props.Get(key); ok {
		p.Setter = &setter
	}
}

func (v *Vm) errToValue(err error) Value {
	if re, ok := err.(*RuntimeError); ok {
		return v.TypeError(re.Msg)
	}
	return v.TypeError(err.Error())
}

// NewRegExp constructs a RegExp object from pattern and flags.
func (v *Vm) NewRegExp(pattern, flags string) (Value, Value, bool) {
	return v.newRegExpObj(pattern, flags)
}

func (v *Vm) newRegExpObj(pattern, flags string) (Value, Value, bool) {
	goPat := pattern
	if containsChar(flags, 'i') {
		goPat = "(?i)" + goPat
	}
	if containsChar(flags, 'm') {
		goPat = "(?m)" + goPat
	}
	if containsChar(flags, 's') {
		goPat = "(?s)" + goPat
	}
	re, err := regexp.Compile(goPat)
	if err != nil {
		return UndefValue(), v.SyntaxError(fmt.Sprintf("Invalid regular expression: /%s/: %v", pattern, err)), true
	}
	proto := v.Realm.ObjectProto
	if reCtor, ok := v.GlobalMap[v.Atoms.Intern("RegExp")]; ok && reCtor.Kind == KindObj {
		if rp := v.getObjProp(reCtor.Obj, v.Names.Prototype); rp.Kind == KindObj {
			proto = rp.Obj
		}
	}
	id := v.Alloc(NewObj(proto, ObjOrdinary))
	v.defineOwn(id, v.Atoms.Intern("source"), v.StrVal(pattern), PropHidden)
	v.defineOwn(id, v.Atoms.Intern("flags"), v.StrVal(flags), PropHidden)
	v.defineOwn(id, v.Atoms.Intern("global"), BoolValue(containsChar(flags, 'g')), PropHidden)
	v.defineOwn(id, v.Atoms.Intern("ignoreCase"), BoolValue(containsChar(flags, 'i')), PropHidden)
	v.defineOwn(id, v.Atoms.Intern("multiline"), BoolValue(containsChar(flags, 'm')), PropHidden)
	v.defineOwn(id, v.Atoms.Intern("lastIndex"), NumValue(0), PropDefault)

	v.defineOwn(id, v.Atoms.Intern("test"), v.NewNativeFunc("test", func(vm *Vm, _ Value, args []Value) Res {
		if len(args) == 0 {
			return Ok(BoolValue(false))
		}
		s, _ := vm.toStringText(args[0])
		return Ok(BoolValue(re.MatchString(s)))
	}), PropHidden)
	v.defineOwn(id, v.Atoms.Intern("exec"), v.NewNativeFunc("exec", func(vm *Vm, _ Value, args []Value) Res {
		if len(args) == 0 {
			return Ok(NullValue())
		}
		s, _ := vm.toStringText(args[0])
		m := re.FindStringSubmatch(s)
		if m == nil {
			return Ok(NullValue())
		}
		vals := make([]Value, len(m))
		for i, part := range m {
			vals[i] = vm.StrVal(part)
		}
		return Ok(vm.NewArray(vals))
	}), PropHidden)
	return ObjValue(id), UndefValue(), false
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

func containsChar(s string, c byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return true
		}
	}
	return false
}
