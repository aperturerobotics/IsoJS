package vm

import "testing"

// TestMarkHotLoops checks that only loop back edges, for loops and backward
// jumps, whose whole body runs in runHot carry LoopHot.
func TestMarkHotLoops(t *testing.T) {
	code := []Op{
		{Code: OpGetLocal},
		{Code: OpRemI},
		{Code: OpSetLocalPop},
		{Code: OpForLoopLt, C: 0},
		{Code: OpGetLocal},
		{Code: OpCall},
		{Code: OpPop},
		{Code: OpForLoopLt, C: 4},
		{Code: OpForLoopLt, C: 9},
		{Code: OpGetLocal},
		{Code: OpJumpUnlessI, A: 14},
		{Code: OpIncLocal},
		{Code: OpJump, A: 9},
		{Code: OpForLoopLe, C: 9},
		{Code: OpJump, A: 16},
		{Code: OpGetLocal},
		{Code: OpJumpIfTrue, A: 18},
		{Code: OpJump, A: 15},
		{Code: OpGetPropLocal},
		{Code: OpArithLocalL, Arith: ArithLt},
		{Code: OpJumpIfFalse, A: 24},
		{Code: OpGetLocal2},
		{Code: OpGetElem},
		{Code: OpJump, A: 18},
		{Code: OpArithLocalL, Arith: ArithLt},
		{Code: OpJumpIfFalse, A: 30},
		{Code: OpCall},
		{Code: OpArithLocalL, Arith: ArithAdd},
		{Code: OpJumpIfFalse, A: 30},
		{Code: OpJump, A: 24},
		{Code: OpArithLocalL, Arith: ArithAdd},
		{Code: OpJumpIfFalse, A: 33},
		{Code: OpJump, A: 30},
		{Code: OpGetLocal2},
		{Code: OpWriteKey},
		{Code: OpDup2},
		{Code: OpGetElem},
		{Code: OpGetLocal},
		{Code: OpAdd},
		{Code: OpSetElem},
		{Code: OpPop},
		{Code: OpGetLocal},
		{Code: OpGetProp},
		{Code: OpSetProp, C: 1},
		{Code: OpSetElemDrop},
		{Code: OpJump, A: 33},
		{Code: OpSetLocalPop},
		{Code: OpConst},
		{Code: OpIterNext, B: 46, Flags: IterNextLoop},
		{Code: OpIterNext, B: 46},
		{Code: OpCall},
		{Code: OpIterNext, B: 50, Flags: IterNextLoop},
	}
	MarkHotLoops(code)
	for i, want := range map[int]bool{3: true, 7: false, 8: false, 12: true, 13: true, 14: false, 17: true, 23: true, 29: false, 32: true, 45: true} {
		if got := code[i].Flags&LoopHot != 0; got != want {
			t.Errorf("op %d: LoopHot %v, want %v", i, got, want)
		}
	}

	// A for-of back edge takes IterLoopHot, as its IterNextLoop flag
	// shares LoopHot's bit; a non-loop step is never marked.
	for i, want := range map[int]bool{48: true, 49: false, 51: false} {
		if got := code[i].Flags&IterLoopHot != 0; got != want {
			t.Errorf("op %d: IterLoopHot %v, want %v", i, got, want)
		}
	}

	// Only the hot loop's comparison fuses with its jump, taking its target.
	if op := code[19]; op.Code != OpArithLocalLJump || op.B != 24 || code[20].Code != OpJumpIfFalse {
		t.Errorf("hot test pair: %+v %+v", op, code[20])
	}
	if code[24].Code != OpArithLocalL || code[27].Code != OpArithLocalL || code[30].Code != OpArithLocalL {
		t.Errorf("cold or arithmetic test pairs fused: %+v %+v %+v", code[24], code[27], code[30])
	}
}

// TestHotOpsDense checks that the opcodes runHot's jump table runs are
// numbered without a wide gap, so the table reaches them all; one past a gap
// walks a compare tree on every dispatch. It skips OpSetLocalPop, which runHot
// tests before its switch, and the nestedHotOp opcodes its second switch runs.
// On amd64 with Go 1.27, gaps of 11 and 15 stayed inside the table and one of
// 30 ended it.
func TestHotOpsDense(t *testing.T) {
	prev := -1
	for c := range 256 {
		if op := OpCode(c); !hotOp(op) || op == OpSetLocalPop || nestedHotOp(op) {
			continue
		}
		if prev >= 0 && c-prev > 16 {
			t.Errorf("hot opcode %d follows hot opcode %d by more than 16", c, prev)
		}
		prev = c
	}
}
