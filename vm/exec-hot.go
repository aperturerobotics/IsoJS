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
		switch op.Code {
		case OpGetLocal:
			if sp == len(stk) {
				break hot
			}
			copyWords(&stk[sp], &stk[base+int(op.A)])
			sp++
		case OpSetLocalPop:
			sp--
			copyWords(&stk[base+int(op.A)], &stk[sp])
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
			break hot
		}
		pc++
	}
	f.PC = pc
	v.Stack = stk[:sp]
	v.budget = budget
}

// LoopHot marks an OpForLoopLt whose body, from its target C up to the loop
// op, holds only opcodes runHot runs. Its back-edge enters runHot, which then
// runs whole iterations; a loop that would leave runHot every iteration pays
// the entry and the write back for nothing, so it stays in runFrames.
const LoopHot uint8 = 1 << 0

// MarkHotLoops sets LoopHot on each OpForLoopLt in code whose body runHot can
// run. Engine translation calls it once per function after the code is
// final; the mark only selects the dispatch loop, so code without it runs the
// same instructions in runFrames.
func MarkHotLoops(code []Op) {
	for i := range code {
		op := &code[i]
		if op.Code != OpForLoopLt || int(op.C) > i {
			continue
		}
		hot := true
		for j := int(op.C); j < i && hot; j++ {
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
		OpAddLocalI, OpIncLocal, OpForLoopLt:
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
