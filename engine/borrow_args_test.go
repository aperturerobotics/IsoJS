package engine_test

import (
	"context"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestNativeArgsSurviveBorrowingCalls checks that a host function which keeps
// its args slice after returning still sees its values after many calls to
// natives that hand their args block back to the slab (Map.set, Set.add,
// Array.prototype.push). Only borrowing natives may return their block. The
// first m.set call fills the slab so keep's args are cut from a live block.
func TestNativeArgsSurviveBorrowingCalls(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{})
	var kept []vm.Value
	s.SetGlobal("keep", s.VM().NativeFunction("keep", 3, func(_ *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		kept = args
		return vm.UndefVal(), nil
	}, vm.UndefVal()))
	_, err := s.EvalRawContext(context.Background(), `
		const m = new Map(), st = new Set(), a = [];
		m.set(0, 0);
		keep(11, 22, 33);
		for (let i = 0; i < 50; i++) { m.set(-i, -i); st.add(-i); a.push(-i, -i, -i); }
		return 0;`)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 3 {
		t.Fatalf("kept %d args, want 3", len(kept))
	}
	for i, want := range []float64{11, 22, 33} {
		if kept[i].Kind != vm.KindNum || kept[i].Num != want {
			t.Fatalf("kept[%d] = %s, want %v", i, s.Format(kept[i]), want)
		}
	}
}
