package vm

import "unsafe"

// runHot runs frame f's numeric, local and loop instructions from f.PC with
// the program counter, operand stack length and step budget in locals. Go
// keeps them in registers here, where the large runFrames switch stores the
// program counter to f.PC and spills its frame state on every dispatch. It
// returns at the first instruction it does not run, a hot opcode whose
// operands need the generic path included, with f.PC at that instruction and
// v.Stack and v.budget written back; runFrames dispatches it next. No
// instruction here calls out, so nothing reads the state in locals before
// the write back.
func (v *Vm) runHot(f *Frame, code []Op, base int, resumable bool) {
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
			if sp == len(stk) {
				break hot
			}
			copyWords(&stk[sp], &stk[base+int(op.A)])
			sp++
		case OpSetLocal:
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
				arithSet(s, op.Arith, s.Num, float64(op.Imm))
			}
		case OpArithLocalL:
			a, b := &stk[base+int(op.A)], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			if !arithHot(b, op.Arith, a.Num, b.Num) {
				arithSet(b, op.Arith, a.Num, b.Num)
			}
		case OpArithLocalR:
			a, b := &stk[sp-1], &stk[base+int(op.A)]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			if !arithHot(a, op.Arith, a.Num, b.Num) {
				arithSet(a, op.Arith, a.Num, b.Num)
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
		case OpUndef, OpNull, OpTrue, OpFalse:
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
		case OpGetLocal2:
			if sp+1 >= len(stk) {
				break hot
			}
			copyWords(&stk[sp], &stk[base+int(op.A)])
			copyWords(&stk[sp+1], &stk[base+int(op.B)])
			sp += 2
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
			*d = Value{Kind: KindNum}
			sp++
			if !arithHot(d, op.Arith, x, y) {
				arithSet(d, op.Arith, x, y)
			}
		case OpLt, OpLe, OpGt, OpGe, OpStrictEq, OpStrictNe:
			a, b := &stk[sp-2], &stk[sp-1]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			*a = Value{Kind: KindBool, Bool: compareOp(op.Code, a.Num, b.Num)}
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
		case OpJumpIfFalse, OpJumpUnlessI, OpJumpUnless:
			taken, pops, ok := condJump(stk[:sp], op)
			if !ok {
				break hot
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
		case OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal:
			a, b := &stk[base+int(op.A)], &stk[base+int(op.B)]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			lt := a.Num < b.Num
			if op.Code == OpJumpIfFalseLeLocal {
				lt = a.Num <= b.Num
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
		default:
			// The opcodes numbered far above the rest take a second switch.
			switch op.Code {
			case OpRemI:
				s := &stk[sp-1]
				if s.Kind != KindNum {
					break hot
				}
				x := s.Num
				if i := int32(x); i > 0 && float64(i) == x {
					s.Num = float64(remFast(uint32(i), uint32(op.Imm), uint64(op.A)|uint64(op.B)<<32))
				} else {
					s.Num = JsRem(x, float64(op.Imm))
				}
			case OpLocalStore:
				x, ok := localStore(stk, base, op)
				if !ok {
					break hot
				}
				stk[base+int(op.A&0xFFFF)] = Value{Kind: KindNum, Num: x}
			default:
				break hot
			}
		}
		pc++
	}
	f.PC = pc
	v.Stack = stk[:sp]
	v.budget = budget
}

// LoopHot marks a loop's back edge, an OpForLoopLt, OpForLoopLe or backward
// OpJump, whose body from its target up to the back edge holds only opcodes
// runHot runs. The back edge enters runHot, which then runs whole
// iterations; a loop that would leave runHot every iteration pays the entry
// and the write back for nothing, so it stays in runFrames.
const LoopHot uint8 = 1 << 0

// MarkHotLoops sets LoopHot on each loop back edge in code whose body runHot
// can run. Engine translation calls it once per function after the code is
// final; the mark only selects the dispatch loop, so code without it runs the
// same instructions in runFrames.
func MarkHotLoops(code []Op) {
	for i := range code {
		op := &code[i]
		var top int
		switch op.Code {
		case OpForLoopLt, OpForLoopLe:
			top = int(op.C)
		case OpJump:
			top = int(op.A)
		default:
			continue
		}
		if top > i {
			continue
		}
		hot := true
		for j := top; j < i && hot; j++ {
			hot = hotOp(code[j].Code)
		}
		if hot {
			op.Flags |= LoopHot
		}
	}
}

// hotOp reports whether runHot has a case for c.
func hotOp(c OpCode) bool {
	switch c {
	case OpGetLocal, OpSetLocalPop, OpSetLocal, OpInt, OpPop, OpAdd, OpSub, OpMul,
		OpAddI, OpSubI, OpMulI, OpArithI, OpRemI, OpArithLocalL, OpArithLocalR,
		OpAddLocalI, OpIncLocal, OpForLoopLt, OpUndef, OpNull, OpTrue, OpFalse,
		OpDup, OpGetLocal2, OpDiv, OpDivI, OpSubLocalI, OpDecLocal, OpArithLocals,
		OpLt, OpLe, OpGt, OpGe, OpStrictEq, OpStrictNe, OpLocalStore, OpJump, OpJumpIfFalse,
		OpJumpUnlessI, OpJumpUnless, OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal,
		OpForLoopLe:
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

// constValue returns the value OpUndef, OpNull, OpTrue or OpFalse pushes.
func constValue(c OpCode) Value {
	switch c {
	case OpNull:
		return Value{Kind: KindNull}
	case OpTrue:
		return Value{Kind: KindBool, Bool: true}
	case OpFalse:
		return Value{Kind: KindBool}
	}
	return Value{Kind: KindUndef}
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

// localStore evaluates an OpLocalStore whose operands are numbers, as
// runFrames does, and reports false for any other operand, which runFrames
// then runs.
func localStore(stk []Value, base int, op *Op) (float64, bool) {
	// Flags 4 to 8 pair the local in the high half of A with the immediate B.
	a := &stk[base+int(op.A>>16)]
	if a.Kind != KindNum || op.Flags > 8 {
		return 0, false
	}
	imm := float64(int32(op.B))
	switch op.Flags {
	case 4:
		return a.Num + imm, true
	case 5:
		return a.Num - imm, true
	case 6:
		return imm - a.Num, true
	case 7:
		return a.Num * imm, true
	case 8:
		return a.Num / imm, true
	}

	// Flags 0 to 3 pair it with the local B.
	b := &stk[base+int(op.B)]
	if b.Kind != KindNum {
		return 0, false
	}
	switch op.Flags {
	case 0:
		return a.Num + b.Num, true
	case 1:
		return a.Num - b.Num, true
	case 2:
		return a.Num * b.Num, true
	}
	return a.Num / b.Num, true
}

// condJump decides a conditional jump on the operand stack stk as runFrames
// does: whether it is taken and how many operands it pops. It reports false
// for an operand whose truth or comparison runFrames resolves, leaving the
// stack as it was.
func condJump(stk []Value, op *Op) (taken bool, pops int, ok bool) {
	// OpJumpIfFalse tests the truth of the top; the others compare numbers.
	n := len(stk)
	switch op.Code {
	case OpJumpIfFalse:
		c := &stk[n-1]
		switch c.Kind {
		case KindBool:
			return !c.Bool, 1, true
		case KindNum:
			return c.Num == 0 || c.Num != c.Num, 1, true
		case KindNull, KindUndef:
			return true, 1, true
		}
		return false, 0, false
	case OpJumpUnlessI:
		a := &stk[n-1]
		if a.Kind != KindNum {
			return false, 0, false
		}
		return !compareNum(op.Arith, a.Num, float64(op.Imm)), 1, true
	}
	a, b := &stk[n-2], &stk[n-1]
	if a.Kind != KindNum || b.Kind != KindNum {
		return false, 0, false
	}
	return !compareNum(op.Arith, a.Num, b.Num), 2, true
}
