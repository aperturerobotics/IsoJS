package vm

import "testing"

// TestMarkHotLoops checks that only loops whose whole body runs in runHot
// carry LoopHot.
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
	}
	MarkHotLoops(code)
	for i, want := range map[int]bool{3: true, 7: false, 8: false} {
		if got := code[i].Flags&LoopHot != 0; got != want {
			t.Errorf("op %d: LoopHot %v, want %v", i, got, want)
		}
	}
}
