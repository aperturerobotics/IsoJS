package vm

import "unsafe"

// runHot runs frame f's hot loop from f.PC: runHotOps runs its instructions
// and returns at the first it does not run; when that one opens or guards a
// nested loop or a pattern, or reads an element at an offset index,
// loopLeaf runs it and runHotOps resumes after it. Running those
// opcodes here rather than in runHotOps keeps its code, and so the register
// allocation its arithmetic cases depend on, as it was: a case there for
// them, even one leaf call, cost loop_arith 0.4 to 3.8 percent more
// instructions. The return and reentry here run once a nested loop's open.
//
// The leaves runHot and runHotOps call (loopLeaf, iterHotStep, cmpLeaf,
// propLeaf, keyLeaf, elemWriteLeaf, arrayElem, arithSet, typedElemLeaf and
// typedPut) are marked go:noinline for the same reason. A plain build
// keeps them out of line by size alone, and the mark changes none of its
// code, but a profile guided build inlines them here, which cost loop_arith
// 2.9 percent more instructions and class_methods 6.7 percent more cycles
// while it sped the call heavy programs 5 to 10 percent.
//
// It reads the frame's code itself: a code slice argument kept the slice's
// capacity live across runFrames' whole loop, one more value reloaded at
// every merge point there.
func (v *Vm) runHot(f *Frame, base int, resumable bool) {
	code := f.Func.Code
	for {
		v.runHotOps(f, code, base, resumable)
		if uint(f.PC) >= uint(len(code)) || !v.loopLeaf(f, &code[f.PC], base) {
			return
		}
		f.PC++
	}
}

// runHotOps runs frame f's numeric, local and loop instructions from f.PC with
// the program counter, operand stack length and step budget in locals. Go
// keeps them in registers here, where the large runFrames switch stores the
// program counter to f.PC and spills its frame state on every dispatch. It
// returns at the first instruction it does not run, a hot opcode whose
// operands need the generic path included, with f.PC at that instruction and
// v.Stack and v.budget written back; runFrames dispatches it next. No
// instruction here calls out, so nothing reads the state in locals before
// the write back. The few cases that call out, the rarer arithmetic
// operators, store the state before the call and load it after: Go keeps
// no copy alive across a call, so it need not spill the three to the stack
// ahead of every dispatch.
func (v *Vm) runHotOps(f *Frame, code []Op, base int, resumable bool) {
	// Load the frame state into locals; the exit below writes it back.
	pc := f.PC
	stk := v.Stack[:cap(v.Stack)]
	sp := len(v.Stack)
	budget := v.budget
hot:
	for uint(pc) < uint(len(code)) {
		op := &code[pc]

		// OpSetLocalPop, the most frequent opcode, sits far above the others;
		// testing it first keeps the switch's opcodes dense enough for a jump
		// table.
		if op.Code == OpSetLocalPop {
			sp--
			copyWords(&stk[base+int(op.A)], &stk[sp])
			pc++
			continue
		}
		switch op.Code {
		case OpGetLocal:
			// A call's callee read with its receiver leaves to runFrames.
			if sp == len(stk) || op.Flags != 0 {
				break hot
			}
			copyWords(&stk[sp], &stk[base+int(op.A)])
			sp++
		case OpSetLocal:
			if op.Flags != 0 {
				break hot
			}
			copyWords(&stk[base+int(op.A)], &stk[sp-1])
		case OpInt:
			if sp == len(stk) {
				break hot
			}
			stk[sp] = Value{Kind: KindNum, Num: float64(op.Imm)}
			sp++
		case OpPop:
			sp--
		case OpAdd:
			a, b := &stk[sp-2], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			a.Num += b.Num
			sp--
		case OpSub:
			a, b := &stk[sp-2], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			a.Num -= b.Num
			sp--
		case OpMul:
			a, b := &stk[sp-2], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			a.Num *= b.Num
			sp--
		case OpNeg:
			s := &stk[sp-1]
			if s.Kind != KindNum {
				break hot
			}
			s.Num = -s.Num
		case OpAddI:
			s := &stk[sp-1]
			if s.Kind != KindNum {
				break hot
			}
			s.Num += float64(op.Imm)
		case OpSubI:
			s := &stk[sp-1]
			if s.Kind != KindNum {
				break hot
			}
			s.Num -= float64(op.Imm)
		case OpMulI:
			s := &stk[sp-1]
			if s.Kind != KindNum {
				break hot
			}
			s.Num *= float64(op.Imm)
		case OpArithI:
			s := &stk[sp-1]
			if s.Kind != KindNum {
				break hot
			}
			if !arithHot(s, op.Arith, s.Num, float64(op.Imm)) {
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				arithSet(s, op.Arith, s.Num, float64(op.Imm))
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
			}
		case OpArithLocalL:
			a, b := &stk[base+int(op.A)], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			if !arithHot(b, op.Arith, a.Num, b.Num) {
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				arithSet(b, op.Arith, a.Num, b.Num)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
			}
		case OpArithLocalR:
			a, b := &stk[sp-1], &stk[base+int(op.A)]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			if !arithHot(a, op.Arith, a.Num, b.Num) {
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				arithSet(a, op.Arith, a.Num, b.Num)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
			}
		case OpAddLocalI:
			s := &stk[base+int(op.A)]
			if s.Kind != KindNum {
				break hot
			}
			s.Num += float64(op.Imm)
		case OpIncLocal:
			s := &stk[base+int(op.A)]
			if s.Kind != KindNum {
				break hot
			}
			s.Num++
		case OpUndef, OpNull, OpTrue, OpFalse, OpUninit:
			if sp == len(stk) {
				break hot
			}
			stk[sp] = constValue(op.Code)
			sp++
		case OpDup:
			if sp == len(stk) {
				break hot
			}
			copyWords(&stk[sp], &stk[sp-1])
			sp++
		case OpConst:
			if sp == len(stk) {
				break hot
			}
			copyWords(&stk[sp], &v.Consts[op.A])
			sp++
		case OpIterNext:
			// A for-of step over a dense plain array pushes the next element
			// or, at the array's end, clears the record and leaves the loop;
			// see iterHotStep. Every other iterator leaves to runFrames, as
			// does a spent budget or a wanted suspension.
			if sp == len(stk) || budget <= 1 {
				break hot
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			el := v.iterHotStep(f, op, base, resumable)
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if el == nil {
				break hot
			}
			copyWords(&stk[sp], el)
			sp++
			continue
		case OpDup2:
			// A compound element update's receiver and key, read once and
			// written once.
			if sp+1 >= len(stk) {
				break hot
			}
			copyWords(&stk[sp], &stk[sp-2])
			copyWords(&stk[sp+1], &stk[sp-1])
			sp += 2
		case OpGetLocal2:
			if sp+1 >= len(stk) {
				break hot
			}
			copyWords(&stk[sp], &stk[base+int(op.A)])
			copyWords(&stk[sp+1], &stk[base+int(op.B)])
			sp += 2
		case OpGetElem:
			// A present element of a dense array at an in range integer
			// index replaces the receiver and key, as runFrames' fast path
			// does, and so does an own data property of an ordinary object
			// at a string key, in its own block so the number read keeps its
			// code; any other read leaves to runFrames. The state is stored
			// around each leaf call, as for arithSet, so none stays live
			// across it.
			k := &stk[sp-1]
			if k.Kind != KindNum {
				if k.Kind != KindStr {
					break hot
				}
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				p := v.keyLeaf(&stk[sp-2], k)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
				if p == nil {
					break hot
				}
				copyWords(&stk[sp-2], p)
				sp--
				pc++
				continue
			}

			// A present element of an array at an in range index is read
			// here, with no call and no state stored; arrayElem answers
			// the rest, an ASCII string unit or nothing.
			o := &stk[sp-2]
			if o.Kind == KindObj {
				if obj := v.Heap.Get(o.Obj()); obj.Kind == ObjArray {
					if i, ok := FastIndex(k.Num); ok && i < len(obj.Items) {
						if p := &obj.Items[i]; p.Kind != KindUninit {
							copyWords(o, p)
							sp--
							pc++
							continue
						}
					}
				}

				// A typed array's numeric element is read by a leaf that
				// writes it over the receiver, with the state stored around
				// it as for keyLeaf.
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				ok := v.typedElemLeaf(o, k.Num)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
				if !ok {
					break hot
				}
				sp--
				pc++
				continue
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			p := v.arrayElem(o, k.Num)
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if p == nil {
				break hot
			}
			copyWords(&stk[sp-2], p)
			sp--
		case OpGetLenLocal:
			// A dense array's length is read here, with no call and no
			// state stored; propLeaf's inline cache answers only ordinary
			// objects, so answering arrays first keeps its order. Any
			// other receiver reads length as OpGetPropLocal does.
			if o := &stk[base+int(op.A)]; o.Kind == KindObj && sp < len(stk) {
				if obj := v.Heap.Get(o.Obj()); obj.Kind == ObjArray && obj.Flags&FlagSparse == 0 {
					stk[sp] = Value{Kind: KindNum, Num: float64(len(obj.Items))}
					sp++
					pc++
					continue
				}
			}
			fallthrough
		case OpGetPropLocal:
			// An own inline cache hit pushes its value; anything else
			// leaves to runFrames.
			if sp == len(stk) {
				break hot
			}

			// An ordinary object's or function's own data property the entry
			// still names, such as Object.keys, is read here, with no call or
			// state stored, as ownPropIC answers it; propLeaf answers the
			// rest.
			o := &stk[base+int(op.A)]
			if o.Kind == KindObj && uint(op.C) < uint(len(f.Func.ICSlots)) {
				if obj := v.Heap.Get(o.Obj()); ownICKind(obj.Kind) {
					if p := ownICHit(&f.Func.ICSlots[op.C], obj, Atom(op.B)); p != nil {
						copyWords(&stk[sp], &p.Value)
						sp++
						pc++
						continue
					}
				}
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			p := v.propLeaf(f, o, Atom(op.B), int(op.C))
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if p.Kind == KindUninit {
				break hot
			}
			stk[sp] = p
			sp++
		case OpSetLocalGetProp:
			// Store the receiver in local A, then read as OpGetProp; on a
			// miss runFrames repeats the store, which is harmless.
			copyWords(&stk[base+int(op.A)], &stk[sp-1])

			// An own cached data property is read here, as in
			// OpGetPropLocal; propLeaf answers the rest.
			o := &stk[sp-1]
			if o.Kind == KindObj && uint(op.C) < uint(len(f.Func.ICSlots)) {
				if obj := v.Heap.Get(o.Obj()); ownICKind(obj.Kind) {
					if p := ownICHit(&f.Func.ICSlots[op.C], obj, Atom(op.B)); p != nil {
						copyWords(o, &p.Value)
						pc++
						continue
					}
				}
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			p := v.propLeaf(f, o, Atom(op.B), int(op.C))
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if p.Kind == KindUninit {
				break hot
			}
			stk[sp-1] = p
		case OpOptChain:
			// A nullish base ends the chain as undefined: a jump to A, or
			// past the one op after this when A is zero. Both go forward.
			if k := stk[sp-1].Kind; k == KindNull || k == KindUndef {
				stk[sp-1] = UndefValue()
				if op.A > 0 {
					pc = int(op.A)
				} else {
					pc += 2
				}
				continue
			}
		case OpGetProp:
			// The same read on the receiver the stack holds, which the
			// value replaces; an own cached data property is read here.
			o := &stk[sp-1]
			if o.Kind == KindObj && uint(op.B) < uint(len(f.Func.ICSlots)) {
				if obj := v.Heap.Get(o.Obj()); ownICKind(obj.Kind) {
					if p := ownICHit(&f.Func.ICSlots[op.B], obj, Atom(op.A)); p != nil {
						copyWords(o, &p.Value)
						pc++
						continue
					}
				}
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			p := v.propLeaf(f, o, Atom(op.A), int(op.B))
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if p.Kind == KindUninit {
				break hot
			}
			stk[sp-1] = p
		case OpSetProp:
			// A cached own write of a non-object value, as runFrames' fast
			// path makes it: the value replaces the object under it unless
			// op.C drops both.
			if stk[sp-1].Kind == KindObj {
				break hot
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			p := v.ownWriteIC(f, &stk[sp-2], Atom(op.A), int(op.B))
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if p == nil {
				break hot
			}
			copyWords(&p.Value, &stk[sp-1])
			if op.C == 0 {
				copyWords(&stk[sp-2], &stk[sp-1])
				sp--
			} else {
				sp -= 2
			}
		case OpWriteKey:
			// A number or string key of an object that is neither a
			// namespace nor a promise is already the property key.
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			kept := v.keyKept(&stk[sp-2], &stk[sp-1])
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if !kept {
				break hot
			}
		case OpSetElem, OpSetElemDrop:
			// A non-object value written over an in range element of an
			// unrestricted dense array; OpSetElem leaves the value in place
			// of the receiver and key, OpSetElemDrop drops all three.
			k := &stk[sp-2]
			if k.Kind != KindNum {
				break hot
			}
			f.PC, v.budget = pc, budget
			v.setStackLen(sp)
			ok := v.elemWriteLeaf(&stk[sp-3], k.Num, &stk[sp-1])
			pc, budget, sp = f.PC, v.budget, len(v.Stack)
			if !ok {
				break hot
			}
			if op.Code == OpSetElem {
				copyWords(&stk[sp-3], &stk[sp-1])
				sp -= 2
			} else {
				sp -= 3
			}
		case OpDiv:
			a, b := &stk[sp-2], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			a.Num /= b.Num
			sp--
		case OpDivI:
			s := &stk[sp-1]
			if s.Kind != KindNum {
				break hot
			}
			s.Num /= float64(op.Imm)
		case OpSubLocalI:
			s := &stk[base+int(op.A)]
			if s.Kind != KindNum {
				break hot
			}
			s.Num -= float64(op.Imm)
		case OpDecLocal:
			s := &stk[base+int(op.A)]
			if s.Kind != KindNum {
				break hot
			}
			s.Num--
		case OpArithLocals:
			a, b := &stk[base+int(op.A)], &stk[base+int(op.B)]
			if a.Kind != KindNum || b.Kind != KindNum || sp == len(stk) {
				break hot
			}
			x, y := a.Num, b.Num
			d := &stk[sp]
			sp++
			if !arithHotPush(d, op.Arith, x, y) {
				*d = Value{Kind: KindNum}
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				arithSet(d, op.Arith, x, y)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
			}
		case OpArithSetLocal:
			a, b := &stk[base+int(op.A)], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			sp--
			if !arithHot(a, op.Arith, a.Num, b.Num) {
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				arithSet(a, op.Arith, a.Num, b.Num)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
			}
		case OpLt, OpLe, OpGt, OpGe, OpStrictEq, OpStrictNe:
			// Numbers compare here; any other pair asks cmpLeaf, which
			// leaves what it cannot answer to runFrames.
			a, b := &stk[sp-2], &stk[sp-1]
			var r bool
			if a.Kind == KindNum && b.Kind == KindNum {
				r = compareOp(op.Code, a.Num, b.Num)
			} else {
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				var ok bool
				r, ok = v.cmpLeaf(op.Code, a, b)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
				if !ok {
					break hot
				}
				a = &stk[sp-2]
			}
			*a = Value{Kind: KindBool, Bool: r}
			sp--
		case OpJump:
			target := int(op.A)
			if target <= pc {
				if budget <= 1 || (resumable && v.SuspendWanted) {
					break hot
				}
				budget--
			}
			pc = target
			continue
		case OpJumpIfFalse, OpJumpIfTrue, OpJumpIfFalseKeep, OpJumpIfTrueKeep, OpJumpNullish, OpJumpIfNotNullishKeep,
			OpJumpUnlessI, OpJumpUnless:
			// The truth jumps test the truth of the top and OpJumpNullish
			// its kind; the others compare numbers. A Keep jump leaves the
			// top in place when taken. An operand runFrames resolves leaves
			// the stack as it was.
			var taken bool
			pops := 1
			switch op.Code {
			case OpJumpIfFalse, OpJumpIfTrue, OpJumpIfFalseKeep, OpJumpIfTrueKeep:
				c := &stk[sp-1]
				switch c.Kind {
				case KindBool:
					taken = !c.Bool
				case KindNum:
					taken = c.Num == 0 || c.Num != c.Num
				case KindNull, KindUndef:
					taken = true
				case KindObj:
					// Every object is truthy.
				case KindStr:
					taken = v.Atoms.empty(c.Str())
				default:
					break hot
				}
				taken = taken == (op.Code == OpJumpIfFalse || op.Code == OpJumpIfFalseKeep)
				if taken && op.Code != OpJumpIfFalse && op.Code != OpJumpIfTrue {
					pops = 0
				}
			case OpJumpNullish:
				k := stk[sp-1].Kind
				taken = (k == KindNull || k == KindUndef) != (op.B != 0)
			case OpJumpIfNotNullishKeep:
				// A ?? default keeps a present value as its result.
				k := stk[sp-1].Kind
				taken = k != KindNull && k != KindUndef
				if taken {
					pops = 0
				}
			case OpJumpUnlessI:
				a := &stk[sp-1]
				if a.Kind != KindNum {
					break hot
				}
				taken = !compareNum(op.Arith, a.Num, float64(op.Imm))
			default:
				a, b := &stk[sp-2], &stk[sp-1]
				if a.Kind == KindNum && b.Kind == KindNum {
					taken = !compareNum(op.Arith, a.Num, b.Num)
				} else {
					f.PC, v.budget = pc, budget
					v.setStackLen(sp)
					r, ok := v.cmpLeaf(arithOpCodes[op.Arith], a, b)
					pc, budget, sp = f.PC, v.budget, len(v.Stack)
					if !ok {
						break hot
					}
					taken = !r
					op = &code[pc]
				}
				pops = 2
			}
			target := int(op.A)
			if taken && target <= pc {
				if budget <= 1 || (resumable && v.SuspendWanted) {
					break hot
				}
				budget--
			}
			sp -= pops
			if taken {
				pc = target
				continue
			}
		case OpArithLocalLJump:
			// The comparison and the OpJumpIfFalse after it: a true result
			// steps over the jump, and a false one jumps to B. Its own case
			// keeps the shared jump case above as compiled before the fusion.
			a, b := &stk[base+int(op.A)], &stk[sp-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				if compareNum(op.Arith, a.Num, b.Num) {
					sp--
					pc += 2
					continue
				}
			} else {
				// Any other pair asks cmpLeaf, branching on its answer here so
				// the number test above stays as compiled before.
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				r, ok := v.cmpLeaf(arithOpCodes[op.Arith], a, b)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
				if !ok {
					break hot
				}
				if r {
					sp--
					pc += 2
					continue
				}
				op = &code[pc]
			}
			target := int(op.B)
			if target <= pc {
				if budget <= 1 || (resumable && v.SuspendWanted) {
					break hot
				}
				budget--
			}
			sp--
			pc = target
			continue
		case OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal:
			a, b := &stk[base+int(op.A)], &stk[base+int(op.B)]
			var lt bool
			if a.Kind == KindNum && b.Kind == KindNum {
				lt = a.Num < b.Num
				if op.Code == OpJumpIfFalseLeLocal {
					lt = a.Num <= b.Num
				}
			} else {
				c := OpLt
				if op.Code == OpJumpIfFalseLeLocal {
					c = OpLe
				}
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				var ok bool
				lt, ok = v.cmpLeaf(c, a, b)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
				if !ok {
					break hot
				}
				op = &code[pc]
			}
			if !lt {
				pc = int(op.C)
				continue
			}
		case OpForLoopLe:
			i, n := &stk[base+int(op.A)], &stk[base+int(op.B)]
			if i.Kind != KindNum || n.Kind != KindNum || budget <= 1 || (resumable && v.SuspendWanted) {
				break hot
			}
			budget--
			i.Num++
			if i.Num <= n.Num {
				pc = int(op.C)
				continue
			}
		case OpForLoopLt:
			i, n := &stk[base+int(op.A)], &stk[base+int(op.B)]
			if i.Kind != KindNum || n.Kind != KindNum || budget <= 1 || (resumable && v.SuspendWanted) {
				break hot
			}
			budget--
			i.Num++
			if i.Num < n.Num {
				pc = int(op.C)
				continue
			}
		case OpLocalStore:
			// Flags 9 is the fused element read x = arr[i + k], which
			// localElem answers for a present dense array element or
			// ASCII string unit; anything else leaves to runFrames. The
			// state is stored around the leaf call, as for OpGetElem.
			if op.Flags == 9 {
				f.PC, v.budget = pc, budget
				v.setStackLen(sp)
				ok := v.localElem(f, base)
				pc, budget, sp = f.PC, v.budget, len(v.Stack)
				if !ok {
					break hot
				}
				break
			}

			// Flags 0 to 3 pair the local in the high half of A with the
			// local B, and 4 to 8 with the immediate B.
			a := &stk[base+int(op.A>>16)]
			if a.Kind != KindNum || op.Flags > 8 {
				break hot
			}
			x, y := a.Num, float64(int32(op.B))
			if op.Flags <= 3 {
				b := &stk[base+int(op.B)]
				if b.Kind != KindNum {
					break hot
				}
				y = b.Num
			}
			var r float64
			switch op.Flags {
			case 0, 4:
				r = x + y
			case 1, 5:
				r = x - y
			case 6:
				r = y - x
			case 2, 7:
				r = x * y
			default:
				r = x / y
			}
			stk[base+int(op.A&0xFFFF)] = Value{Kind: KindNum, Num: r}
		default:
			// OpRemI, OpRemIStore and OpArithLocalI stay numbered far above
			// the rest and take this second switch: moved into the jump
			// table, the register moves the allocator added around their
			// handlers cost loop_arith 14% more cycles than here.
			switch op.Code {
			case OpRemI, OpRemIStore:
				s := &stk[sp-1]
				if s.Kind != KindNum {
					break hot
				}
				// Any other dividend leaves for runFrames's JsRem: with no
				// call here, op and s need not survive one, so the allocator
				// keeps them out of the spills at every dispatch.
				x := s.Num
				i := int32(x)
				if i <= 0 || float64(i) != x {
					break hot
				}
				r := float64(remFast(uint32(i), uint32(op.Imm), uint64(op.A)|uint64(op.B)<<32))

				// The stored form writes the local whole from the register,
				// so the loop carried value skips the stack slot.
				if op.Code == OpRemIStore {
					sp--
					stk[base+int(op.C)] = Value{Kind: KindNum, Num: r}
				} else {
					s.Num = r
				}
			case OpArithLocalI:
				a := &stk[base+int(op.A)]
				if a.Kind != KindNum || sp == len(stk) {
					break hot
				}
				x, y := a.Num, float64(op.Imm)
				d := &stk[sp]
				sp++
				if !arithHotPush(d, op.Arith, x, y) {
					*d = Value{Kind: KindNum}
					f.PC, v.budget = pc, budget
					v.setStackLen(sp)
					arithSet(d, op.Arith, x, y)
					pc, budget, sp = f.PC, v.budget, len(v.Stack)
				}
			default:
				break hot
			}
		}
		pc++
	}
	f.PC = pc
	v.setStackLen(sp)
	v.budget = budget
}

// localElem runs the fused element read x = arr[i + k] at f.PC in the frame
// at base, the OpLocalStore with Flags 9: the index local sits in the low
// half of op.B and k in its high half, the array local in the high half of
// op.A and the target in its low half. It stores the element and reports
// true when arrayElem answers, and otherwise changes nothing. It reads op
// itself so runHot holds no operand across the call.
func (v *Vm) localElem(f *Frame, base int) bool {
	// Only a number index with a present element answers.
	op := &f.Func.Code[f.PC]
	k := &v.Stack[base+int(op.B&0xFFFF)]
	if k.Kind != KindNum {
		return false
	}
	p := v.arrayElem(&v.Stack[base+int(op.A>>16)], k.Num+float64(int16(op.B>>16)))
	if p == nil {
		return false
	}

	// The element lands in the target local.
	copyWords(&v.Stack[base+int(op.A&0xFFFF)], p)
	return true
}

// loopLeaf runs op, an opcode that opens or guards a loop nested in a hot
// loop, in the frame at base for runHot, after runHotOps has stored its state
// and stopped at op, and reports false, changing nothing, when runFrames must
// run it. A for-of or array pattern opens an array record over a walked
// plain array, which runs no program code; any other source leaves. A
// for-in lists its keys into a private array record as runFrames does; a
// promise or namespace source leaves, as does one with a Proxy on its chain.
// A try block's push and pop run as runFrames runs them; a throw leaves
// runHot before the handler runs.
//
//go:noinline
func (v *Vm) loopLeaf(f *Frame, op *Op, base int) bool {
	switch op.Code {
	case OpGetIter:
		top := len(v.Stack) - 1
		if (op.Flags != iterForOf && op.Flags != iterDestructure) || !v.openArrayRecord(v.Stack[top], base+int(op.A)) {
			return false
		}
		v.Stack = v.Stack[:top]
	case OpForIn:
		top := len(v.Stack) - 1
		src := v.Stack[top]
		if v.isPromise(src) || v.IsNamespace(src) || (v.proxied && src.Kind == KindObj && v.proxyOnChain(src.Obj()) != NoID) {
			return false
		}
		keys, err := v.forInKeys(src)
		if err != nil {
			return false
		}
		at := base + int(op.A)
		v.Stack[at], v.Stack[at+1] = v.forInRecord(keys), NumValue(0)
		v.Stack = v.Stack[:top]
	case OpPushCatch, OpPushFinally:
		v.handlers = append(v.handlers, Handler{PC: op.A, SP: uint32(len(v.Stack))})
	case OpPopTry:
		if len(v.handlers) > int(f.HBase) {
			v.handlers = v.handlers[:len(v.handlers)-1]
		}
	case OpIterStep:
		// An array pattern's step over an open array record reads the
		// element as runFrames does, or undefined at the end, where the
		// record's array is cleared; any other record leaves.
		at := base + int(op.A)
		if !v.arrayRecord(at) {
			return false
		}
		val, ok := v.stepArrayRecord(at)
		if !ok {
			v.Stack[at] = UndefValue()
		}
		v.Stack = append(v.Stack, val)
	case OpIterClose:
		// An array record, open or done, has nothing to close; any other
		// iterator's return may run code, so it leaves.
		at := base + int(op.A)
		if v.Stack[at+1].Kind != KindNum {
			return false
		}
		v.Stack[at] = UndefValue()
	case OpGetElemLocalOff:
		// An element read at a local index plus an offset pushes a present
		// element as runFrames does first; any other operands leave for
		// its generic read.
		return v.pushLocalElem(base, op)
	case OpJumpIfUnwalked:
		// A literal pattern binds from the stack, falling through, while
		// the VM walks arrays itself; a patched protocol leaves for
		// runFrames to take the jump to the generic walk.
		return v.arraysWalked()
	case OpPrivate:
		// A private member an object has; a getter, a setter or an error
		// leaves.
		return v.privateLeaf(f, op)
	default:
		return false
	}
	return true
}

// iterHotStep runs for-of step op, a loop's entry OpIterNext or its back
// edge, in the frame at base for runHot, which stores its state first. A
// next element from iterNextFast is returned with f.PC at the loop body; the
// back edge charges it as a backward jump. At an array record's end it
// returns iterHotEnd's answer. It returns nil, changing nothing, when
// runFrames must take the step: a hole, a sparse array, another iterator or
// a wanted suspension at a back edge. It reads the suspension flag and op
// itself and answers in one pointer, because runHot holding more across the
// call spills the registers its arithmetic cases use; the back edge's
// element path runs first and alone, as it does for every element.
//
//go:noinline
func (v *Vm) iterHotStep(f *Frame, op *Op, base int, resumable bool) *Value {
	// A loop's entry step charges nothing and leaves past the loop at its end.
	at := base + int(op.A)
	if op.Flags&IterNextLoop == 0 {
		if el := v.iterNextFast(at); el != nil {
			f.PC++
			return el
		}
		return v.iterHotEnd(f, at, int(op.B), 0)
	}

	// A back edge yields to a wanted suspension; runFrames suspends there.
	if resumable && v.SuspendWanted {
		return nil
	}
	if el := v.iterNextFast(at); el != nil {
		v.budget--
		f.PC = int(op.B)
		return el
	}
	return v.iterHotEnd(f, at, f.PC+1, 1)
}

// iterHotEnd ends the loop over the array record at stack slot at when the
// record is spent, the step stepArrayRecord ends: it clears the record as
// runFrames does, charges cost steps, points f.PC at next and returns the
// stack's top slot, popped, so that runHot pushing it back leaves the stack
// as it was. It returns nil, changing nothing, for any other record.
func (v *Vm) iterHotEnd(f *Frame, at, next int, cost int32) *Value {
	// Only a spent array record ends here.
	if !v.arrayRecordDone(at) {
		return nil
	}

	// Spare a for-in's private array for the next for-in, clear the record,
	// charge the step and pop the slot runHot pushes back.
	if id := v.Stack[at].Obj(); v.Heap.Get(id).Flags&FlagForInRecord != 0 {
		v.forInSpare = id
	}
	v.Stack[at] = UndefValue()
	v.budget -= cost
	f.PC = next
	top := len(v.Stack) - 1
	v.Stack = v.Stack[:top]
	return &v.Stack[:top+1][top]
}

// LoopHot marks a loop's back edge, an OpForLoopLt, OpForLoopLe or backward
// OpJump (IterLoopHot marks a for-of OpIterNext), whose body from its target
// up to the back edge holds only opcodes runHot runs, less any literal
// pattern's generic walk (unwalkedEnd). The back edge enters
// runHot, which then runs whole iterations; a loop that would leave runHot
// every iteration pays the entry and the write back for nothing, so it stays
// in runFrames.
const LoopHot uint8 = 1 << 0

// IterLoopHot is LoopHot for a for-of back edge, an OpIterNext with
// IterNextLoop, whose low bit IterNextLoop already holds.
const IterLoopHot uint8 = 1 << 1

// loopHotFlag returns the bit that marks back edge c hot.
func loopHotFlag(c OpCode) uint8 {
	if c == OpIterNext {
		return IterLoopHot
	}
	return LoopHot
}

// MarkHotLoops sets LoopHot on each loop back edge in code whose body runHot
// can run, and fuses that body's comparison and branch pairs. Engine
// translation calls it once per function after the code is final; the mark
// only selects the dispatch loop, and runFrames runs a fused pair as its two
// instructions, so code without the mark runs the same instructions there.
func MarkHotLoops(code []Op) {
	for i := range code {
		op := &code[i]
		var top int
		switch op.Code {
		case OpForLoopLt, OpForLoopLe:
			top = int(op.C)
		case OpJump:
			top = int(op.A)
		case OpIterNext:
			if op.Flags&IterNextLoop == 0 {
				continue
			}
			top = int(op.B)
		default:
			continue
		}
		if top > i {
			continue
		}
		hot := true
		for j := top; j < i && hot; j++ {
			c := code[j].Code
			hot = hotOp(c) || loopLeafOp(c) || handlerOp(c)

			// Code the loop runs only on a rare path costs it nothing: an
			// array literal pattern's generic walk runs only once a
			// program patches array iteration, which leaves runHot at
			// the OpJumpIfUnwalked guarding it; a branch that ends in a
			// throw leaves runHot at its first opcode runHot lacks, just
			// before the throw would leave it anyway; and a catch block
			// runs only after a throw, which has left runHot already.
			end := max(unwalkedEnd(code, j), throwEnd(code, j), catchEnd(code, top, j))
			if end > j && end <= i {
				j = end - 1
			}
		}
		if hot {
			op.Flags |= loopHotFlag(op.Code)
			fuseHotTests(code[top:i])
		}
	}
}

// unwalkedEnd returns the end of the generic walk that the OpJumpIfUnwalked
// at j guards, or 0 for any other instruction. The compiler lays a pattern
// out as the guard, the stores from the stack, an OpJump past the walk and
// then the walk the guard targets, so the jump before that target holds the
// walk's end; a layout without that jump returns 0.
func unwalkedEnd(code []Op, j int) int {
	// Only the guard opens a walk.
	if code[j].Code != OpJumpIfUnwalked {
		return 0
	}

	// The jump that skips the walk sits just before the guard's target.
	at := int(code[j].A)
	if at <= j+1 || at > len(code) || code[at-1].Code != OpJump || int(code[at-1].A) < at {
		return 0
	}
	return int(code[at-1].A)
}

// throwEnd returns the target of the conditional jump at j when the
// instructions it skips run straight into an OpThrow just before that
// target, or 0 otherwise: the code of if (c) throw e, which the loop runs
// only on its way out. A skipped instruction that can branch returns 0, so
// no path through the block reaches past the throw.
func throwEnd(code []Op, j int) int {
	// Only a conditional jump forward to just past a throw opens a block.
	switch code[j].Code {
	case OpJumpIfFalse, OpJumpIfTrue, OpJumpUnless, OpJumpUnlessI:
	default:
		return 0
	}
	at := int(code[j].A)
	if at <= j+1 || at > len(code) || code[at-1].Code != OpThrow {
		return 0
	}

	// Every instruction before the throw falls through to the next.
	for k := j + 1; k < at-1; k++ {
		if branchOp(code[k].Code) {
			return 0
		}
	}
	return at
}

// catchEnd returns the end of the catch block that follows the OpJump at j
// when that jump closes a try block opened between top and j, or 0
// otherwise. The compiler lays a try out as OpPushCatch, the body,
// OpPopTry, an OpJump past the catch block and then the catch block the
// OpPushCatch targets, so only a throw reaches that block.
func catchEnd(code []Op, top, j int) int {
	// The jump must follow the try's OpPopTry and skip the block after it.
	if code[j].Code != OpJump || j == 0 || code[j-1].Code != OpPopTry || int(code[j].A) <= j+1 {
		return 0
	}

	// A catch handler in the loop must start right after the jump.
	for k := top; k < j; k++ {
		if code[k].Code == OpPushCatch && int(code[k].A) == j+1 {
			return int(code[j].A)
		}
	}
	return 0
}

// branchOp reports whether c can move control anywhere but the next
// instruction other than by throwing: a jump, a loop back edge, a
// conditional skip, a handler install or a return.
func branchOp(c OpCode) bool {
	switch c {
	case OpJump, OpJumpIfFalse, OpJumpIfTrue, OpJumpIfFalseKeep, OpJumpIfTrueKeep,
		OpJumpIfNotNullishKeep, OpJumpIfNotUndef, OpJumpNullish, OpJumpUnless, OpJumpUnlessI,
		OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal, OpJumpIfUnwalked, OpJumpIfEntries,
		OpArithLocalLJump, OpForLoopLt, OpForLoopLe, OpIterNext, OpOptChain, OpOptCall,
		OpAsyncClose, OpPushCatch, OpPushFinally, OpPopTry, OpReturn, OpCtorReturn:
		return true
	}
	return false
}

// fuseHotTests rewrites each OpArithLocalL comparison in a hot loop body
// whose next instruction is the OpJumpIfFalse testing it into
// OpArithLocalLJump, which runHot runs as one dispatch. The jump stays in
// place for runFrames and for any jump that lands on it.
func fuseHotTests(body []Op) {
	for j := 0; j+1 < len(body); j++ {
		op, next := &body[j], &body[j+1]
		if op.Code != OpArithLocalL || next.Code != OpJumpIfFalse {
			continue
		}
		switch op.Arith {
		case ArithLt, ArithLe, ArithGt, ArithGe, ArithStrictEq, ArithStrictNe:
			op.Code, op.B = OpArithLocalLJump, next.A
		}
	}
}

// hotOp reports whether runHot has a case for c. Go compiles the dense run of
// runHot's case values to a jump table and reaches any value past a wide gap
// through a compare tree first, so number a new hot opcode beside the others
// (TestHotOpsDense): OpArithLocalLJump appended after OpRemIStore turned the
// whole table into a compare tree and slowed loop_arith 28%, and OpLocalStore
// at 132 walked the compare tree on every dispatch. The opcodes in runHot's
// second switch, nestedHotOp, are the measured exception.
func hotOp(c OpCode) bool {
	switch c {
	case OpGetLocal, OpSetLocalPop, OpSetLocal, OpInt, OpPop, OpAdd, OpSub, OpMul,
		OpAddI, OpSubI, OpMulI, OpNeg, OpArithI, OpRemI, OpRemIStore, OpArithLocalL, OpArithLocalR,
		OpAddLocalI, OpIncLocal, OpForLoopLt, OpUndef, OpNull, OpTrue, OpFalse, OpUninit,
		OpDup, OpGetLocal2, OpDiv, OpDivI, OpSubLocalI, OpDecLocal, OpArithLocals, OpArithSetLocal,
		OpLt, OpLe, OpGt, OpGe, OpStrictEq, OpStrictNe, OpLocalStore, OpJump, OpJumpIfFalse, OpJumpIfTrue,
		OpJumpNullish, OpJumpUnlessI, OpJumpUnless, OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal,
		OpForLoopLe, OpArithLocalI, OpGetElem, OpGetPropLocal, OpGetLenLocal, OpArithLocalLJump,
		OpGetProp, OpSetLocalGetProp, OpOptChain, OpJumpIfNotNullishKeep, OpJumpIfFalseKeep, OpJumpIfTrueKeep, OpSetProp, OpWriteKey,
		OpSetElem, OpSetElemDrop, OpDup2, OpConst, OpIterNext:
		return true
	}
	return false
}

// copyWords copies src to dst as two 8 byte words. A 16 byte copy cannot
// forward from the narrow Kind or Num store that last wrote src, and stalls
// until that store retires; each word forwards from its own store. Value
// holds no pointers, so the copy needs no write barrier.
func copyWords(dst, src *Value) {
	d, s := (*[2]uint64)(unsafe.Pointer(dst)), (*[2]uint64)(unsafe.Pointer(src))
	d[0] = s[0]
	d[1] = s[1]
}

// arithHot evaluates addition, subtraction and multiplication into dst and
// reports whether op was one of them; the caller sends any other operator to
// arithSet. Inline, the common operators skip that call and the register
// spills around it.
func arithHot(dst *Value, op ArithOp, x, y float64) bool {
	switch op {
	case ArithAdd:
		dst.Num = x + y
	case ArithSub:
		dst.Num = x - y
	case ArithMul:
		dst.Num = x * y
	default:
		return false
	}
	return true
}

// arithHotPush is arithHot for a freshly pushed stack slot, writing the whole
// KindNum value once instead of zeroing Num and overwriting it.
func arithHotPush(dst *Value, op ArithOp, x, y float64) bool {
	switch op {
	case ArithAdd:
		*dst = Value{Kind: KindNum, Num: x + y}
	case ArithSub:
		*dst = Value{Kind: KindNum, Num: x - y}
	case ArithMul:
		*dst = Value{Kind: KindNum, Num: x * y}
	default:
		return false
	}
	return true
}

// constValue returns the value OpUndef, OpNull, OpTrue, OpFalse or OpUninit
// pushes. A hot loop reads an uninitialized binding only through
// OpGetLocalChk, which leaves runHot, so the sentinel it stores here is
// checked there as in runFrames.
func constValue(c OpCode) Value {
	switch c {
	case OpUninit:
		return Value{Kind: KindUninit}
	case OpNull:
		return Value{Kind: KindNull}
	case OpTrue:
		return Value{Kind: KindBool, Bool: true}
	case OpFalse:
		return Value{Kind: KindBool}
	}
	return Value{Kind: KindUndef}
}

// cmpLeaf evaluates comparison opcode c on a and b, two values of v.Stack,
// for runHot, which stores its state before the call so nothing of its own
// stays live across it, and passes the opcode its op names. It answers a
// strict equality of any pair itself and asks relLeaf for a relational; ok
// is false for a pair neither answers, which runFrames decides. It neither
// throws nor changes the VM's stack, budget or frames.
//
//go:noinline
func (v *Vm) cmpLeaf(c OpCode, a, b *Value) (r, ok bool) {
	switch c {
	case OpStrictEq:
		return v.StrictEq(*a, *b), true
	case OpStrictNe:
		return !v.StrictEq(*a, *b), true
	case OpLt, OpLe, OpGt, OpGe:
		return v.relLeaf(c, a, b)
	}
	return false, false
}

// relLeaf evaluates relational c on a and b for cmpLeaf when both are flat
// strings, comparing their text in UTF-16 order without flattening or
// converting anything; ok is false for any other pair.
func (v *Vm) relLeaf(c OpCode, a, b *Value) (r, ok bool) {
	// Only two flat strings compare here.
	if a.Kind != KindStr || b.Kind != KindStr {
		return false, false
	}
	ta, oka := v.Atoms.flatText(a.Str())
	tb, okb := v.Atoms.flatText(b.Str())
	if !oka || !okb {
		return false, false
	}
	return compareStrings(c, ta, tb), true
}

// compareOp evaluates OpLt, OpLe, OpGt, OpGe, OpStrictEq or OpStrictNe on two
// numbers.
func compareOp(c OpCode, x, y float64) bool {
	switch c {
	case OpLt:
		return x < y
	case OpLe:
		return x <= y
	case OpGt:
		return x > y
	case OpGe:
		return x >= y
	case OpStrictEq:
		return x == y
	}
	return x != y
}

// nestedHotOp reports whether runHot reaches c through the second switch in
// its default case rather than its jump table.
func nestedHotOp(c OpCode) bool {
	return c == OpRemI || c == OpRemIStore || c == OpArithLocalI
}

// loopLeafOp reports whether c is an opcode runHot runs through loopLeaf
// when runHotOps stops at it: a nested loop's open and try block, an array
// pattern's open, steps and close, a literal pattern's guard, an element
// read at a local index plus an offset, and a private member's read or write.
func loopLeafOp(c OpCode) bool {
	switch c {
	case OpGetIter, OpForIn, OpPushCatch, OpPushFinally, OpPopTry, OpIterStep, OpIterClose,
		OpGetElemLocalOff, OpJumpIfUnwalked, OpPrivate:
		return true
	}
	return false
}

// handlerOp reports whether c is an opcode runHot leaves at that a hot loop
// body may still hold: the for-of close guard's OpIterCloseQuiet and
// OpThrow sit in a handler that runs only after a throw, which has left
// runHot already, so they cost the loop nothing. A throw statement in the
// body's own path leaves runHot there, as any opcode it lacks does.
func handlerOp(c OpCode) bool {
	return c == OpIterCloseQuiet || c == OpThrow
}

// sliceHeader is the runtime layout of a Go slice, for setStackLen.
type sliceHeader struct {
	data     unsafe.Pointer
	len, cap int
}

// setStackLen stores n as v.Stack's length and touches neither its array
// pointer nor its capacity. runHotOps writes its stack length back through
// this rather than v.Stack = stk[:sp]: storing the array pointer into the
// heap allocated Vm runs a GC write barrier whenever the collector is
// marking, 12 percent of record_reads on one core. The self reslice
// v.Stack = v.Stack[:sp] also avoids the barrier but adds a capacity check,
// and its branch moved enough registers to cost loop_arith 11 percent. The
// caller guarantees 0 <= n <= cap(v.Stack): runHotOps's sp indexes stk,
// which is v.Stack[:cap(v.Stack)] for the whole call, since no callout there
// grows the stack. TestSetStackLen checks the layout against the runtime's.
func (v *Vm) setStackLen(n int) {
	(*sliceHeader)(unsafe.Pointer(&v.Stack)).len = n
}
