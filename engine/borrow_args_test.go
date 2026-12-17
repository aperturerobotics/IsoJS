package engine_test

import (
	"context"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestNativeArgsSurviveBorrowingCalls checks that a host function which keeps
// its args slice after returning still sees its values after many calls to
// natives that read their arguments in place on the operand stack (Map.set,
// Set.add, Array.prototype.push). Only those borrowing natives may get a view
// of the stack; the others need a copy that outlives the call.
func TestNativeArgsSurviveBorrowingCalls(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{})
	var kept []vm.Value
	s.SetGlobal("keep", s.VM().NativeFunction("keep", 3, func(_ *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		kept = args
		return vm.UndefVal(), nil
	}, vm.UndefVal()))
	_, err := s.EvalRawContext(context.Background(), `
		const m = new Map(), st = new Set(), a = [];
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

// TestStringMethodsBorrowAcrossConversions checks that String methods, which
// borrow their arguments, still read the right arguments after converting an
// object receiver or argument runs program code. That code's frames reuse the
// operand stack the borrowed view points into, so a method must copy every
// argument before its first conversion.
func TestStringMethodsBorrowAcrossConversions(t *testing.T) {
	// Each conversion calls clobber, whose frame overwrites the stack slots
	// the method's arguments were passed in. The methods are called as
	// properties, since Function.prototype.call would pass them a copy.
	s := engine.NewSessionWithConfig(engine.SessionConfig{})
	got, err := s.EvalRawContext(context.Background(), `
		function clobber(a, b, c, d, e, f) { return a + b + c + d + e + f; }
		const p = String.prototype;
		const recv = {
			toString() { clobber(1, 2, 3, 4, 5, 6); return "a-b-c"; },
			replace: p.replace, split: p.split, concat: p.concat,
		};
		const len = { valueOf() { clobber(7, 7, 7, 7, 7, 7); return 5; } };
		return [
			recv.replace("-", "+"),
			recv.split("-", 2).join(","),
			recv.concat("X", "Y"),
			"ab".padEnd(len, "xy"),
		].join("|");`)
	if err != nil {
		t.Fatal(err)
	}

	// Compare against the values passed.
	if want := `"a+b-c|a,b|a-b-cXY|abxyx"`; s.Format(got) != want {
		t.Fatalf("got %s, want %s", s.Format(got), want)
	}
}
