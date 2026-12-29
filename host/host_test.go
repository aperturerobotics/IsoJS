package host

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/hostfunc"
)

func TestGlobalNames(t *testing.T) {
	// Verify expected global count and boundary entries.
	if len(GlobalNames) != 65 {
		t.Fatalf("len(GlobalNames) = %d, want 65", len(GlobalNames))
	}
	if GlobalNames[0] != "require" || GlobalNames[len(GlobalNames)-1] != "AggregateError" {
		t.Fatalf("first/last = %q/%q, want require/AggregateError", GlobalNames[0], GlobalNames[len(GlobalNames)-1])
	}
}

func TestBoundaryInstallAndCall(t *testing.T) {
	// Attach a host boundary to a real engine.Session VM and call a host function from JS.
	sess := engine.NewSession(io.Discard)
	b := NewBoundary(t.Context(), sess.VM(), engine.LaunchInline)

	add := hostfunc.NewHostFunction(func(args []hostfunc.HostValue, _ *hostfunc.Call) hostfunc.Returned {
		var sum float64
		for _, a := range args {
			if n, ok := a.AsFloat64(); ok {
				sum += n
			}
		}
		return hostfunc.ReturnValue(hostfunc.NumberValue(sum))
	}).Named("add")

	if err := Install(b, "hostAdd", hostfunc.HostValue{Kind: hostfunc.HostKindFunction, FuncVal: add}); err != nil {
		t.Fatalf("Install(hostAdd) error = %v", err)
	}

	val, err := sess.Eval("hostAdd(19, 23)")
	if err != nil {
		t.Fatalf("Eval() error = %v", err)
	}
	if val.Num != 42 {
		t.Fatalf("hostAdd(19, 23) = %+v, want 42", val)
	}
}
