package vm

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
			stk[sp] = stk[base+int(op.A)]
			sp++
		case OpSetLocalPop:
			sp--
			stk[base+int(op.A)] = stk[sp]
		case OpSetLocal:
			stk[base+int(op.A)] = stk[sp-1]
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
			arithSet(s, op.Arith, s.Num, float64(op.Imm))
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
			arithSet(b, op.Arith, a.Num, b.Num)
		case OpArithLocalR:
			a, b := &stk[sp-1], &stk[base+int(op.A)]
			if a.Kind != KindNum || b.Kind != KindNum {
				break hot
			}
			arithSet(a, op.Arith, a.Num, b.Num)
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
