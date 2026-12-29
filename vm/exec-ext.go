package vm

import (
	"fmt"
	"math"
	"strconv"
)

// execExtOp executes extended compiler opcodes (fused local ops, spread/rest,
// iterators, destructuring, optional chaining, regex, and classes).
func (v *Vm) execExtOp(f *Frame, op *Op) execStatus {
	switch op.Code {
	case OpLocalStore:
		return v.execLocalStore(f, op)
	case OpAddMulLocals, OpSubMulLocals, OpMulAddLocals, OpMulSubLocals, OpDot2Locals:
		return v.execFusedTriad(f, op)
	case OpGetElemLocalOff:
		if v.pushLocalElem(f.Base+2, op) {
			return execContinue
		}
		arr := v.Stack[f.Base+2+int(op.A)]
		key, st := v.localElemKey(v.Stack[f.Base+2+int(op.B)], op.Imm)
		if st != execContinue {
			return st
		}
		return v.execGetElem(arr, key)
	case OpPrepElemLocalOff:
		arr := v.Stack[f.Base+2+int(op.A)]
		key, st := v.localElemKey(v.Stack[f.Base+2+int(op.B)], op.Imm)
		if st != execContinue {
			return st
		}
		v.push(arr)
		v.push(key)
	case OpSetElemLocalOff:
		val := v.pop()
		arr := v.Stack[f.Base+2+int(op.A)]
		key, st := v.localElemKey(v.Stack[f.Base+2+int(op.B)], op.Imm)
		if st != execContinue {
			return st
		}
		if errV, st := v.execSetElem(arr, key, val); st != execContinue {
			return v.throwOp(errV)
		}
		v.push(val)

	// Spread and rest.
	case OpArraySpread:
		// Step the source to its end, then append its values.
		src := v.pop()
		arr := v.top()
		if errVal := v.densifyWalked(src); errVal != nil {
			return v.throwOp(*errVal)
		}

		// A dense array the VM walks itself spreads its items as they are,
		// holes as undefined: the steps its exotic iterator would take, which
		// open for no fuel and call nothing.
		if src.Kind == KindObj && arr.Kind == KindObj && v.spreadsDirect(src.Obj()) {
			items := v.Heap.Get(src.Obj()).Items
			aObj := v.Heap.Get(arr.Obj())
			if len(aObj.Items)+len(items) > v.caps.arrayLen {
				return v.throwOp(v.RangeError("Invalid array length"))
			}
			v.markContainedAll(items)
			at := len(aObj.Items)
			aObj.Items = v.Heap.AppendItems(aObj.Items, items...)
			for i := at; i < len(aObj.Items); i++ {
				if aObj.Items[i].Kind == KindUninit {
					aObj.Items[i] = UndefValue()
				}
			}
			break
		}
		byCall := v.spreadsByCall(src)
		it, next, errVal := v.openIter(src, iterSpread)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		// A generator source pushes onto the literal itself, so the cap
		// counts what it already holds; any other source collects on its
		// own first, and the spread frame appends what it collected unchecked.
		have := 0
		if arr.Kind == KindObj {
			have = len(v.Heap.Get(arr.Obj()).Items)
		}
		items, errVal := v.iterCollect(it, next, have, byCall)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		if arr.Kind == KindObj {
			aObj := v.Heap.Get(arr.Obj())
			if !byCall && len(aObj.Items)+len(items) > v.caps.arrayLen {
				return v.throwOp(v.RangeError("Invalid array length"))
			}
			// An empty literal adopts the list iterCollect built for it, which
			// nothing else holds, rather than copying it.
			v.markContainedAll(items)
			if len(aObj.Items) == 0 && cap(aObj.Items) < len(items) {
				aObj.Items = items
			} else {
				aObj.Items = v.Heap.AppendItems(aObj.Items, items...)
			}
		}
	case OpObjectSpread:
		src := v.pop()
		dst := v.top()
		if v.isPromise(src) {
			return v.throwOp(v.notInspectable("Object spread"))
		}
		if v.IsNamespace(src) {
			return v.throwOp(v.NamespaceNotData("Object spread", src.Obj()))
		}
		if dst.Kind == KindObj {
			if errVal, isErr := v.copyEnumerable(dst.Obj(), src, keySet{}, int(op.A)); isErr {
				return v.throwOp(errVal)
			}
		}
	case OpArgPush:
		// Slide the argument below its count and count it, capped at the
		// array length cap as the arguments array it once went into was.
		top := len(v.Stack) - 1
		count := v.Stack[top-1].Num
		if count >= float64(v.caps.arrayLen) {
			return v.throwOp(v.RangeError("Invalid array length"))
		}
		v.Stack[top-1] = v.Stack[top]
		v.Stack[top] = NumValue(count + 1)
	case OpArgSpread:
		return v.execArgSpread()
	case OpCallSpread, OpNewSpread:
		// The arguments already lie above the callee (and the receiver of a
		// call) as a plain call's do, under their count, so the call or
		// construction runs as the plain instruction would: a closure or
		// class body as a frame of this loop, a borrowing native on the
		// operand stack.
		argc := int(v.pop().Num)
		if op.Code == OpNewSpread {
			return v.execNewInstruction(argc)
		}
		return v.execCallInstruction(argc)

	// Iterators and for-in / for-of.
	case OpForIn:
		at := iterSlots(f, op.A)
		src := v.pop()
		if v.isPromise(src) {
			return v.throwOp(v.notInspectable("for...in"))
		}
		if v.IsNamespace(src) {
			names, errVal := v.NamespaceNames(src.Obj())
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			v.Stack[at], v.Stack[at+1] = v.NewArray(names), NumValue(0)
			break
		}

		// The keys are a private array, stepped in place as an array record;
		// a Proxy's come through its traps, which may throw.
		keys, err := v.proxyForIn(src)
		if err != nil {
			return v.throwOp(v.ErrorValue(err))
		}
		v.Stack[at], v.Stack[at+1] = v.forInRecord(keys), NumValue(0)
	case OpGetIter, OpGetAsyncIter:
		// Open the record; an async one adapts a sync iterator. A for-of
		// loop or array pattern over a walked array steps it in place.
		at := iterSlots(f, op.A)
		if op.Code == OpGetIter && (op.Flags == iterForOf || op.Flags == iterDestructure) && v.openArrayRecord(v.top(), at) {
			v.pop()
			break
		}
		var it, next Value
		var errVal *Value
		if op.Code == OpGetAsyncIter {
			it, next, errVal = v.openAsyncIter(v.pop(), op.Flags)
		} else {
			it, next, errVal = v.openIter(v.pop(), op.Flags)
		}
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.Stack[at] = it
		v.Stack[at+1] = next
	case OpIterNext, OpIterStep:
		// IterNext pushes the next value or jumps to B; IterStep pushes the
		// next value or undefined. A finished record's iterator is cleared,
		// so nothing closes it again.
		at := iterSlots(f, op.A)
		val, ok, errVal := v.recordStep(at)
		if errVal != nil {
			v.Stack[at] = UndefValue()
			return v.throwOp(*errVal)
		}
		if !ok {
			v.Stack[at] = UndefValue()
			if op.Code == OpIterNext {
				f.PC = int(op.B)
				return execContinue
			}
		}
		v.push(val)
	case OpIterRest:
		items, errVal := v.iterRest(f, op.A)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(v.NewArray(items))
	case OpAsyncClose:
		// Take the iterator out of its slot and push its return() result
		// for the await that follows, or jump to B when it has none.
		at := iterSlots(f, op.A)
		it := v.Stack[at]
		v.Stack[at] = UndefValue()
		r, skip, errVal := v.asyncClose(it)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		if skip {
			f.PC = int(op.B)
			return execContinue
		}
		v.push(r)
	case OpIterClose, OpIterCloseQuiet:
		// Take the iterator out of its slot and close it; an array or
		// entries record has nothing to close.
		at := iterSlots(f, op.A)
		it := v.Stack[at]
		v.Stack[at] = UndefValue()
		if k := v.Stack[at+1].Kind; k == KindNum || k == KindBool {
			if k == KindBool && it.Kind == KindObj {
				v.releaseEntries(it.Obj())
			}
			break
		}
		if errVal := v.iterClose(it); errVal != nil && op.Code != OpIterCloseQuiet {
			return v.throwOp(*errVal)
		}
	case OpDelegateCall:
		// Forward a yield* request, kind in the low bits of Flags, with the
		// received value to the iterator in slot A. A request the VM answers
		// itself pushes the value and skips the OpDelegateResult that
		// follows, or takes its exit once done; a missing throw or return
		// leaves the received value and jumps to B.
		received := v.pop()
		at := iterSlots(f, op.A)
		it, next := v.Stack[at], v.Stack[at+1]
		kind := op.Flags & 3

		// The record's next costs a native's fifty each step, as psychoscript
		// calls it.
		if kind == ReqNext && !v.callsClosure(next) {
			v.spend(NativeFuel)
		}
		if op.Flags&delegateAsync == 0 && next.Kind == KindUndef && it.Kind == KindObj {
			if kind == ReqNext && v.enterDelegate(f, it.Obj(), received) {
				return execContinue
			}
			val, done, missing, errVal := v.delegateDirect(it, kind, received)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			if missing {
				v.push(received)
				f.PC = int(op.B)
				return execContinue
			}
			v.push(val)
			if f.PC < len(f.Func.Code) && f.Func.Code[f.PC].Code == OpDelegateResult {
				if done {
					f.PC = int(f.Func.Code[f.PC].A)
				} else {
					f.PC = delegateContinue(f.Func.Code, f.PC+1)
				}
			}
			return execContinue
		}
		if kind == ReqNext && next.Kind == KindObj && next.Obj() == v.Realm.AsyncGenNext {
			val := received
			if op.Flags&delegateNoArg != 0 {
				val = UndefValue()
			}
			if st, ok := v.stepDirect(f, it, val); ok {
				return st
			}
		}
		if a := v.fromSyncOf(it); a != nil {
			if kind != ReqNext {
				v.spend(NativeFuel)
			}
			p, errVal := v.asyncFromSyncCall(a, kind, received, op.Flags&delegateNoArg != 0)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			v.push(p)
			return execContinue
		}
		r, missing, errVal := v.delegateCall(it, next, kind, received, op.Flags&delegateNoArg != 0)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		if missing {
			v.push(received)
			f.PC = int(op.B)
			return execContinue
		}
		v.push(r)
	case OpDelegateResult:
		// Push the value of a delegated result object of request kind B,
		// jumping to A once it is done.
		val, done, errVal := v.iterResultParts(v.pop(), uint8(op.B))
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(val)
		if done {
			f.PC = int(op.A)
		} else {
			f.PC = delegateContinue(f.Func.Code, f.PC)
		}

	// Destructuring.
	case OpDestructElem:
		// A destructured promise reads its members as data, with no missing
		// await check, as in psychoscript.
		key := v.pop()
		base := v.pop()
		if v.isPromise(base) {
			a, errVal := v.propKey(key)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			return v.pushRes(v.getProp(base.Obj(), a, base))
		}
		return v.execGetElem(base, key)
	case OpDestructProp:
		return v.execDestructProp(f, op)
	case OpObjRest:
		return v.execObjRest(int(op.A))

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
		callee := v.Stack[len(v.Stack)-2]
		if callee.Kind == KindNull || callee.Kind == KindUndef {
			v.pop()
			v.pop()
			v.push(UndefValue())
			if op.A > 0 {
				f.PC = int(op.A)
			} else if f.PC < len(f.Func.Code) {
				f.PC++
			}
		}
	case OpGetPropW:
		o := v.pop()
		if e := v.updateBase(o, Atom(op.A)); e != nil {
			return v.throwOp(*e)
		}
		return v.execGetProp(f, o, Atom(op.A), -1)
	case OpGetMethod:
		// AssignICSlots stamps the method load's cache slot into B.
		return v.execGetProp(f, v.pop(), Atom(op.A), int(op.B))
	case OpThrowConst:
		return v.throwOp(v.TypeError("Cannot assign to constant '" + v.Atoms.Text(Atom(op.A)) + "'."))
	case OpToKey:
		// An object converts with the string hint first, and a symbol it
		// gives stays the key (ToPropertyKey); any other value keys by text.
		val := v.pop()
		if val.Kind == KindObj && !v.OpaqueOperand(val) {
			prim, thrown := v.primitiveOf(val, HintString)
			if thrown != nil {
				return v.throwOp(*thrown)
			}
			val = prim
		}
		if val.Kind != KindSym {
			s, errVal := v.toStringText(val)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			val = v.StrVal(s)
		}
		v.push(val)
	case OpToNumeric:
		val := v.pop()
		if e := v.dataOperand(val, updateNotData(op.A == 1)); e != nil {
			return v.throwOp(*e)
		}
		val, thrown := v.toNumeric(val)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		if val.Kind != KindBigInt {
			n, errVal := v.toNumber(val)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			val = NumValue(n)
		}
		v.push(val)
	case OpCheckObject:
		// Only an async close checks its awaited return() result.
		if v.top().Kind != KindObj {
			return v.throwOp(v.TypeError("Iterator return() result must be an object."))
		}
	case OpRequireCoercible:
		top := v.top()
		if top.Kind == KindNull || top.Kind == KindUndef {
			t := "undefined"
			if top.Kind == KindNull {
				t = "null"
			}
			return v.throwOp(v.TypeError("Cannot destructure " + t + " as it is " + t + "."))
		}

	// Regular expressions.
	case OpRegExp:
		pat, _ := v.toStringText(v.Consts[op.A])
		flags, _ := v.toStringText(v.Consts[op.B])
		reObj, errVal, isErr := v.NewRegExp(pat, flags)
		if isErr {
			return v.throwOp(errVal)
		}
		v.push(reObj)

	// Classes and accessors.
	case OpClass:
		if errVal, ok := v.defineClass(op.B != 0); !ok {
			return v.throwOp(errVal)
		}
	case OpCtorReturn:
		ret, ok := v.ctorReturn(f)
		if !ok {
			return v.throwOp(ret)
		}
		return v.returnOp(ret)
	case OpDefineAccessor:
		fn := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			v.defineAccessorHalf(obj.Obj(), Atom(op.A), fn, op.Flags)
		}
	case OpDefineAccessorElem:
		fn := v.pop()
		key := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			a, errVal := v.propKey(key)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			v.defineAccessorHalf(obj.Obj(), a, fn, op.Flags)
		}
	case OpNewTarget:
		return execContinue
	case OpSetLiteralProto:
		proto := v.pop()
		switch o := v.Heap.Get(v.top().Obj()); proto.Kind {
		case KindObj:
			o.Proto = proto.Obj()
		case KindNull:
			o.Proto = NoID
		}
	case OpPrivate:
		return v.execPrivate(f, op)
	case OpDefineClassField:
		val := v.pop()
		key := v.pop()
		obj := v.top()
		if obj.Kind == KindObj {
			a, errVal := v.propKey(key)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			if errVal, ok := v.defineField(obj.Obj(), a, val); !ok {
				return v.throwOp(errVal)
			}
		}
	case OpWriteKey:
		key, errVal := v.writeKey(v.Stack[len(v.Stack)-2], v.top())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.Stack[len(v.Stack)-1] = key
	case OpNameByKey:
		v.nameByKey(op.A)
	case OpSetFields:
		v.setFields()
	case OpInitStatic:
		if errVal, ok := v.initStatic(); !ok {
			return v.throwOp(errVal)
		}
	case OpSuperBind:
		v.Stack[f.Base+1] = v.pop()
	case OpHome:
		v.push(v.homeOf(f))
	case OpSetHome:
		// The literal's accessor or computed method reads super through
		// the object it is defined on.
		n := len(v.Stack)
		fn, home := v.Stack[n-1], v.Stack[n-1-int(op.A)]
		if fn.Kind == KindObj && home.Kind == KindObj {
			if cl := v.Heap.Get(fn.Obj()).Closure(); cl != nil {
				cl.Home = home.Obj()
			}
		}
	case OpSuperCall:
		return v.superCall(f, op)
	case OpGetSuper:
		if errVal, ok := v.getSuper(Atom(op.A), op.Flags); !ok {
			return v.throwOp(errVal)
		}
	case OpPutSuper:
		if errVal, ok := v.putSuper(Atom(op.A), op.Flags); !ok {
			return v.throwOp(errVal)
		}
	default:
		return v.throwOp(v.TypeError(fmt.Sprintf("unsupported opcode %d", op.Code)))
	}
	return execContinue
}

func (v *Vm) execLocalStore(f *Frame, op *Op) execStatus {
	// Decode the destination and left local slots and read the left operand.
	dst := int(op.A & 0xFFFF)
	lhs := int(op.A >> 16)
	aVal := v.Stack[f.Base+2+lhs]
	if e := v.localOperands(f, op, aVal); e != nil {
		return v.throwOp(*e)
	}
	var out Value
	switch op.Flags {
	case 0: // LocalOpAdd
		bVal := v.Stack[f.Base+2+int(op.B)]
		if aVal.Kind == KindNum && bVal.Kind == KindNum {
			out = NumValue(aVal.Num + bVal.Num)
		} else if aVal.Kind == KindStr && bVal.Kind == KindStr {
			str, ok := v.concatPair(aVal.Str(), bVal.Str())
			if !ok {
				return v.throwOp(*v.stringLengthError())
			}
			out = StrValue(str)
		} else {
			sum, thrown := v.addValues(aVal, bVal)
			if thrown != nil {
				return v.throwOp(*thrown)
			}
			out = sum
		}
	case 1, 2, 3: // LocalOpSub, LocalOpMul, LocalOpDiv
		res, st := v.localArith(localArithOps[op.Flags], aVal, v.Stack[f.Base+2+int(op.B)])
		if st != execContinue {
			return st
		}
		out = res
	case 4, 5, 7, 8: // LocalOpAddI, LocalOpSubI, LocalOpMulI, LocalOpDivI
		res, st := v.localArith(localArithOps[op.Flags], aVal, NumValue(float64(int32(op.B))))
		if st != execContinue {
			return st
		}
		out = res
	case 6: // LocalOpSubImm
		res, st := v.localArith(OpSub, NumValue(float64(int32(op.B))), aVal)
		if st != execContinue {
			return st
		}
		out = res
	case 9: // LocalOpGetElem
		idxSlot := int(op.B & 0xFFFF)
		key, st := v.localElemKey(v.Stack[f.Base+2+idxSlot], int32(int16(op.B>>16)))
		if st != execContinue {
			return st
		}
		if st := v.execGetElem(aVal, key); st != execContinue {
			return st
		}
		out = v.pop()
	default:
		out = UndefValue()
	}
	v.Stack[f.Base+2+dst] = out
	return execContinue
}

// localArithOps maps a local store's arithmetic kind to the binary operator
// it fuses; LocalOpSubImm reuses OpSub with its operands swapped.
var localArithOps = [9]OpCode{1: OpSub, 2: OpMul, 3: OpDiv, 4: OpAdd, 5: OpSub, 7: OpMul, 8: OpDiv}

// localArith computes a fused local a code b: two numbers directly, and
// anything else through execBinary, so a string concatenates, a BigInt
// mixes or computes, and an object converts once, as the unfused operator
// would.
func (v *Vm) localArith(code OpCode, a, b Value) (Value, execStatus) {
	if a.Kind == KindNum && b.Kind == KindNum {
		switch code {
		case OpAdd:
			return NumValue(a.Num + b.Num), execContinue
		case OpSub:
			return NumValue(a.Num - b.Num), execContinue
		case OpMul:
			return NumValue(a.Num * b.Num), execContinue
		}
		return NumValue(a.Num / b.Num), execContinue
	}
	if st := v.execBinary(code, a, b); st != execContinue {
		return UndefValue(), st
	}
	return v.pop(), execContinue
}

// localElemKey returns the key of a fused element access local[idx + off],
// where a negative off stands for idx - |off|: idx itself without an
// offset, a number's sum directly, and otherwise the unfused operator
// through execBinary, so a string index concatenates or converts and a
// BigInt index refuses to mix.
func (v *Vm) localElemKey(idx Value, off int32) (Value, execStatus) {
	switch {
	case off == 0:
		return idx, execContinue
	case idx.Kind == KindNum:
		return NumValue(idx.Num + float64(off)), execContinue
	case off < 0:
		return v.localArith(OpSub, idx, NumValue(float64(-off)))
	}
	return v.localArith(OpAdd, idx, NumValue(float64(off)))
}

// localOperands checks the operands of the local store op: a binary
// operator's left a and right local B, or an immediate operator's a alone.
// An element read takes anything.
func (v *Vm) localOperands(f *Frame, op *Op, a Value) *Value {
	switch {
	case op.Flags <= 3:
		return v.dataOperands(a, v.Stack[f.Base+2+int(op.B)])
	case op.Flags <= 8:
		return v.dataOperand(a, binaryNotData)
	}
	return nil
}

func (v *Vm) execFusedTriad(f *Frame, op *Op) execStatus {
	// Refuse an opaque operand before converting any.
	for _, slot := range [3]uint32{op.A, op.B, op.C} {
		if e := v.dataOperand(v.Stack[f.Base+2+int(slot)], binaryNotData); e != nil {
			return v.throwOp(*e)
		}
	}

	// Convert the three local operands to numbers, throwing on the first
	// failure.
	a, errA := v.toNumber(v.Stack[f.Base+2+int(op.A)])
	if errA != nil {
		return v.throwOp(*errA)
	}
	b, errB := v.toNumber(v.Stack[f.Base+2+int(op.B)])
	if errB != nil {
		return v.throwOp(*errB)
	}
	c, errC := v.toNumber(v.Stack[f.Base+2+int(op.C)])
	if errC != nil {
		return v.throwOp(*errC)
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
	return execContinue
}

// CollectIterable drains src through the iteration protocol, as for-of does,
// and returns its values; psychoscript's builtins report a non-iterable with
// the for-of message.
func (v *Vm) CollectIterable(src Value) ([]Value, error) {
	var out []Value
	err := v.EachIterable(src, func(val Value) error {
		out = append(out, val)
		return nil
	})
	return out, err
}

// EachIterable calls fn with each value of src's for-of iteration as the
// iterator yields it. When fn fails, the iterator is closed, as a for-of
// loop's abrupt exit does, and fn's error is returned; an error from the
// close is dropped, since the earlier failure wins.
func (v *Vm) EachIterable(src Value, fn func(Value) error) error {
	// Densify any sparse array in src, then open its for-of iterator.
	if errVal := v.densifyWalked(src); errVal != nil {
		return v.Throw(*errVal)
	}

	// Walk a plain array the VM iterates in place, as openArrayRecord does
	// for a for of loop: its values iterator would cost no fuel, call
	// nothing and close silently, and each step reads the array again
	// through arrayIterElem as that iterator's step does, so fn may change
	// the array between steps.
	if src.Kind == KindObj {
		id := src.Obj()
		if t := v.Heap.Get(id); t.Kind == ObjArray && t.Data() == nil && v.arrayWalked(id) {
			for idx := 0; ; idx++ {
				el, ok := v.arrayIterElem(id, v.Heap.Get(id), idx)
				if !ok {
					return nil
				}
				if err := fn(el); err != nil {
					return err
				}
			}
		}
	}

	// Open any other iterable's for of iterator.
	it, next, errVal := v.openIter(src, iterForOf)
	if errVal != nil {
		return v.Throw(*errVal)
	}

	// Step the iterator, handing each value to fn.
	for {
		val, ok, errVal := v.iterStep(it, next)
		if errVal != nil {
			return v.Throw(*errVal)
		}
		if !ok {
			return nil
		}
		if err := fn(val); err != nil {
			v.iterClose(it)
			return err
		}
	}
}

// defineAccessorHalf defines one half of accessor key on object id, as an
// object literal's or class body's get and set do: an existing accessor keeps
// its other half, and any other property is replaced. flags holds
// AccessorSetter and AccessorClass.
func (v *Vm) defineAccessorHalf(id Id, key Atom, fn Value, flags uint8) {
	// Redefining a protector slot makes the protector read it again.
	v.rewalk(id, key)

	// Choose the attributes: non-writable by default, configurable only for class
	// bodies.
	obj := v.Heap.Get(id)
	attrs := PropDefault &^ PropWritable
	if flags&AccessorClass != 0 {
		attrs = PropConfigurable
	}

	// Start from the new property, keeping the other half of an existing accessor.
	p := Prop{Key: key, Value: UndefValue(), Flags: attrs}
	var get, set *Value
	if old, ok := obj.Props.Get(key); ok && old.IsAccessor() {
		get, set = v.Heap.Getter(old), v.Heap.Setter(old)
	}

	// Store the function as the setter or the getter.
	if flags&AccessorSetter != 0 {
		set = &fn
	} else {
		get = &fn
	}
	v.Heap.SetAccessor(&p, get, set)
	v.noteAccessor(key)

	// Replace the existing property or append the new one, then reshape the
	// object.
	v.Heap.ownProps(obj)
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
	// Record where this program's constants, prototypes and templates will start.
	constBase := uint32(len(v.Consts))
	protoBase := uint32(len(v.Protos))
	tplBase := uint32(len(v.templates))

	// Map each of the program's globals to a slot in the VM's global table,
	// skipping the index map when the program adds no globals or the table is small.
	var globalRemap []uint32
	if len(vp.Globals) > 0 {
		globalRemap = make([]uint32, len(vp.Globals))
		var globalIndex map[Atom]uint32
		if len(v.GlobalNames) > 32 {
			globalIndex = make(map[Atom]uint32, len(v.GlobalNames))
			for i, a := range v.GlobalNames {
				globalIndex[a] = uint32(i)
			}
		}
		for i, a := range vp.Globals {
			found := false
			var idx uint32
			if globalIndex != nil {
				idx, found = globalIndex[a]
			} else {
				for j, existing := range v.GlobalNames {
					if existing == a {
						idx, found = uint32(j), true
						break
					}
				}
			}
			if found {
				globalRemap[i] = idx
				if val, exists := v.GlobalMap[a]; exists {
					v.Globals[idx] = val
				}
				continue
			}
			idx = uint32(len(v.GlobalNames))
			if globalIndex != nil {
				globalIndex[a] = idx
			}
			globalRemap[i] = idx
			v.GlobalNames = append(v.GlobalNames, a)
			if val, exists := v.GlobalMap[a]; exists {
				v.Globals = append(v.Globals, val)
			} else {
				v.Globals = append(v.Globals, UninitValue())
			}
		}
	}

	// Rebase each prototype's operands onto the appended tables and record whether
	// it needs extra arguments.
	for _, fp := range vp.Protos {
		usesExtra := false
		for i := range fp.Code {
			op := &fp.Code[i]
			switch op.Code {
			case OpRest, OpArguments:
				usesExtra = true
			case OpConst, OpArithK, OpConstArithLocal, OpGetElemConcat:
				op.A += constBase
			case OpRegExp:
				op.A += constBase
				op.B += constBase
			case OpClosure:
				op.A += protoBase
			case OpTemplate:
				op.A += tplBase
			case OpGetGlobal, OpSetGlobal, OpDeclareGlobal, OpBindGlobal, OpTypeofGlobal:
				if int(op.A) < len(globalRemap) {
					op.A = globalRemap[op.A]
				}
			}
		}
		fp.NoExtra = !usesExtra
		fp.classifyBody()
	}

	// Append the constants and patch BigInt constants, then append templates and
	// prototypes.
	v.Consts = append(v.Consts, vp.Consts...)
	for _, bi := range vp.BigInts {
		idx := constBase + bi.Index
		if int(idx) < len(v.Consts) && bi.Value != nil {
			v.Consts[idx] = v.bigVal(bi.Value)
		}
	}
	v.templates = append(v.templates, vp.Templates...)
	v.padTemplateObjs()
	v.Protos = append(v.Protos, vp.Protos...)
	return vp.Protos[0]
}

// NewNativeFunc creates a callable native function object bound to Function.prototype.
func (v *Vm) NewNativeFunc(name string, fn func(*Vm, Value, []Value) Res) Value {
	obj := NewObj(v.Realm.FunctionProto, ObjNative)
	obj.SetNative(&NativeData{
		Name: name,
		Fn: func(vm *Vm, this Value, args []Value, _ Id) Res {
			return fn(vm, this, args)
		},
	})
	return ObjValue(v.Alloc(obj))
}

// NewNativeFuncWithData creates a callable native function object carrying data
// and carving its NativeData payload from the VM's native slab.
func (v *Vm) NewNativeFuncWithData(name string, data Value, fn NativeFn) Value {
	// Carve a native payload from the heap slab and bind it to a new function object.
	nd := v.Heap.newNative()
	nd.Name = name
	nd.Data = data
	nd.Fn = fn
	obj := NewObj(v.Realm.FunctionProto, ObjNative)
	obj.SetNative(nd)
	return ObjValue(v.Alloc(obj))
}

// execObjRest runs OpObjRest: it takes the n keys an object pattern names,
// already keys (static names or ToKey results), and the object under them off
// the stack and pushes a copy of the object without them.
func (v *Vm) execObjRest(n int) execStatus {
	// Read the keys as atoms, then drop them.
	var excl keySet
	at := len(v.Stack) - n
	for _, k := range v.Stack[at:] {
		a, errVal := v.propKey(k)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		excl.add(a)
	}
	v.Stack = v.Stack[:at]

	// Copy what is left of a source that is data.
	src := v.pop()
	if v.isPromise(src) {
		return v.throwOp(v.notInspectable("Object destructuring"))
	}
	if v.IsNamespace(src) {
		return v.throwOp(v.NamespaceNotData("Object destructuring", src.Obj()))
	}
	out := v.NewObject()
	if errVal, isErr := v.copyEnumerable(out, src, excl, 0); isErr {
		return v.throwOp(errVal)
	}
	v.push(ObjValue(out))
	return execContinue
}

// copyEnumerable copies the own enumerable properties, symbols last, of src onto
// dst as new data properties, as object spread and object rest do: getters run
// in key order, a string spreads its UTF-16 units, and keys in excl are
// skipped. Null, undefined and other primitives copy nothing. dst is the
// fresh ordinary object the spread or rest builds, so each key is defined as
// an object literal's is, keeping dst on the shared shape tree. more is the
// count of properties the literal defines after the copy, which a record
// copy reserves room for along with its own.
func (v *Vm) copyEnumerable(dst Id, src Value, excl keySet, more int) (Value, bool) {
	switch src.Kind {
	case KindObj:
		// An ordinary record copies from its table in one pass.
		if v.copyRecord(dst, src.Obj(), excl, more) {
			break
		}

		if thrown, failed := v.copyListed(dst, src, excl); failed {
			return thrown, true
		}
	case KindStr:
		if text, ok := v.Atoms.ASCIIText(src.Str()); ok {
			if len(text)+more > 0 && excl.n == 0 && excl.many == nil {
				v.ReserveProps(dst, len(text)+more)
				more = 0
			}
			for i := 0; i < len(text); i++ {
				key, ok := v.Atoms.LookupIndex(i)
				if !ok {
					key = v.Atoms.Intern(strconv.Itoa(i))
				}
				if !excl.has(key) {
					c := v.CharStr(uint16(text[i]))
					v.defineLiteral(dst, key, &c)
				}
			}
		} else {
			units := v.Atoms.Units(src.Str())
			if len(units)+more > 0 && excl.n == 0 && excl.many == nil {
				v.ReserveProps(dst, len(units)+more)
				more = 0
			}
			for i, u := range units {
				key, ok := v.Atoms.LookupIndex(i)
				if !ok {
					key = v.Atoms.Intern(strconv.Itoa(i))
				}
				if !excl.has(key) {
					c := v.CharStr(u)
					v.defineLiteral(dst, key, &c)
				}
			}
		}
	}

	// Leave room for the later fields after any copy, since a record copy
	// of no keys and every other source reserve none.
	if more > 0 {
		v.ReserveProps(dst, more)
	}
	return UndefValue(), false
}

// copyListed is copyEnumerable for an object read key by key. Only its frame
// may hold src, dst and the keys while getters and traps run, so nothing
// collects until it returns.
func (v *Vm) copyListed(dst Id, src Value, excl keySet) (Value, bool) {
	// List string keys then symbols.
	defer v.releaseLocals(v.holdLocals())
	keys, err := v.ListKeys(nil, src.Obj(), true)
	if err != nil {
		return v.ErrorValue(err), true
	}

	// Copy each that is still enumerable when reached.
	for _, k := range keys {
		if excl.has(k) {
			continue
		}
		s, ok, err := v.SlotFor(src.Obj(), k)
		if err != nil {
			return v.ErrorValue(err), true
		}
		if !ok || !s.Enumerable {
			continue
		}
		r := v.getProp(src.Obj(), k, src)
		if r.IsErr {
			return r.Err, true
		}
		v.defineLiteral(dst, k, &r.Value)
	}
	return UndefValue(), false
}

// copyRecord is copyEnumerable for an ordinary src whose enumerable
// properties are all data properties: no getter can run, so one pass over
// the table copies them without listing keys or looking each up again. Its
// table order differs from key order only by where index keys and symbols
// sit, and dst lists its own keys in key order, index keys first and
// symbols last, so the copy lists the same keys in the same order. It
// reserves room for more properties after its own, and reports false,
// copying nothing, for any other src.
func (v *Vm) copyRecord(dst, src Id, excl keySet, more int) bool {
	// Qualify the source and count its enumerable keys.
	obj := v.Heap.Get(src)
	if obj.Kind != ObjOrdinary {
		return false
	}
	n := 0
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if p.Flags&PropEnumerable == 0 {
			continue
		}
		if p.IsAccessor() {
			return false
		}
		n++
	}
	if n == 0 {
		return true
	}

	// Copy them into room reserved once, with the literal's later fields.
	// Defining on dst runs no code and allocates no object, so obj stays
	// valid.
	v.ReserveProps(dst, n+more)
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if p.Flags&PropEnumerable != 0 && !excl.has(p.Key) {
			v.defineLiteral(dst, p.Key, &p.Value)
		}
	}
	return true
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
	obj := v.Heap.Get(fn.Obj())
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
		shown = "[" + v.Atoms.Text(Atom(key.Sym())) + "]"
	} else {
		shown = v.Text(key.Str())
	}
	switch mode {
	case 1:
		shown = "get " + shown
	case 2:
		shown = "set " + shown
	}
	v.defineOwn(fn.Obj(), v.Names.Name, v.StrVal(shown), PropConfigurable)
}

// ForOf iterates src as for-of does, calling each with every value in turn.
// When each returns an error, the iterator is closed, as a loop body's throw
// closes it, and the error is returned.
func (v *Vm) ForOf(src Value, each func(Value) error) error {
	// Open the iterator, then step it until it is done.
	it, next, errVal := v.openIter(src, iterForOf)
	if errVal != nil {
		return v.Throw(*errVal)
	}
	for {
		val, ok, errVal := v.iterStep(it, next)
		if errVal != nil {
			return v.Throw(*errVal)
		}
		if !ok {
			return nil
		}

		// A failing body closes the iterator; its own error is discarded.
		if err := each(val); err != nil {
			v.iterClose(it)
			return err
		}
	}
}

// execArgSpread runs OpArgSpread: it steps the source on top to its end and
// pushes its values below the argument count under it, adding their number
// to the count. The arguments are capped at the array length cap, as the
// array they once went into was; a source stepped in its spread frame checks
// only its own list, as OpArraySpread's does.
func (v *Vm) execArgSpread() execStatus {
	// Take the source and the count.
	src := v.pop()
	count := int(v.pop().Num)
	if errVal := v.densifyWalked(src); errVal != nil {
		return v.throwOp(*errVal)
	}

	// A dense array the VM walks itself spreads its items as they are,
	// holes as undefined, as OpArraySpread spreads it.
	if src.Kind == KindObj && v.spreadsDirect(src.Obj()) {
		items := v.Heap.Get(src.Obj()).Items
		if count+len(items) > v.caps.arrayLen {
			return v.throwOp(v.RangeError("Invalid array length"))
		}
		at := len(v.Stack)
		v.Stack = append(v.Stack, items...)
		for i := at; i < len(v.Stack); i++ {
			if v.Stack[i].Kind == KindUninit {
				v.Stack[i] = UndefValue()
			}
		}
		v.push(NumValue(float64(count + len(items))))
		return execContinue
	}

	// Any other source collects its values first.
	byCall := v.spreadsByCall(src)
	it, next, errVal := v.openIter(src, iterSpread)
	if errVal != nil {
		return v.throwOp(*errVal)
	}
	items, errVal := v.iterCollect(it, next, count, byCall)
	if errVal != nil {
		return v.throwOp(*errVal)
	}

	// Then pushes them, unchecked when its spread frame collected them.
	if !byCall && count+len(items) > v.caps.arrayLen {
		return v.throwOp(v.RangeError("Invalid array length"))
	}
	v.Stack = append(v.Stack, items...)
	v.push(NumValue(float64(count + len(items))))
	return execContinue
}

// execDestructProp runs OpDestructProp, the read of one named member of a
// destructured base. An own inline cache hit, a dense array's length or a
// measured string's length replaces the base in place, as runFrames'
// OpGetProp fast path does; a promise is no ordinary object, so it always
// misses there and reads its members as data, with no missing await check,
// as in psychoscript.
func (v *Vm) execDestructProp(f *Frame, op *Op) execStatus {
	// Answer from the leaf readers first.
	n := len(v.Stack) - 1
	if p := v.propLeaf(f, &v.Stack[n], Atom(op.A), int(op.B)); p.Kind != KindUninit {
		v.Stack[n] = p
		return execContinue
	}

	// Otherwise read the member through the full property read.
	base := v.pop()
	if v.isPromise(base) {
		return v.pushRes(v.getProp(base.Obj(), Atom(op.A), base))
	}
	return v.execGetProp(f, base, Atom(op.A), int(op.B))
}
