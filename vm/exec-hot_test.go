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
	}
	MarkHotLoops(code)
	for i, want := range map[int]bool{3: true, 7: false, 8: false, 12: true, 13: true, 14: false, 17: true} {
		if got := code[i].Flags&LoopHot != 0; got != want {
			t.Errorf("op %d: LoopHot %v, want %v", i, got, want)
		}
	}
}
