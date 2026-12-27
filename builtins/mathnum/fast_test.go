package builtins

import (
	"math"
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// TestMathFastMatchesHost runs each Math method that has a fast path and its
// host function on the same number arguments, which the fast path must take. A call instruction runs the
// fast path and every other call the host function, so the two must agree,
// signed zero and NaN included.
func TestMathFastMatchesHost(t *testing.T) {
	// Install Math and pick number arguments that reach every edge case.
	v := jsvm.NewDefault()
	Install(v)
	mathObj := v.GetGlobal("Math")
	xs := []float64{0, math.Copysign(0, -1), 0.5, -0.5, 1.5, -2.5, 3, 2147483648, math.Inf(1), math.Inf(-1), math.NaN(), 1e308}
	names := []string{"max", "min", "abs", "acos", "acosh", "asin", "asinh", "atan", "atan2", "atanh", "floor", "ceil", "round", "trunc", "sign", "sqrt", "cbrt", "pow", "cos", "cosh", "sin", "sinh", "tan", "tanh", "log", "log2", "log10", "log1p", "exp", "expm1", "f16round", "imul", "hypot", "fround", "clz32"}

	// Build the argument lists: none, one, and every ordered pair and triple
	// drawn from a few values.
	lists := [][]jsvm.Value{nil}
	for _, a := range xs {
		lists = append(lists, []jsvm.Value{jsvm.NumVal(a)})
		for _, b := range xs {
			lists = append(lists, []jsvm.Value{jsvm.NumVal(a), jsvm.NumVal(b)})
		}
	}
	lists = append(lists, []jsvm.Value{jsvm.NumVal(1), jsvm.NumVal(math.NaN()), jsvm.NumVal(3)})

	// Compare the fast result with the host result for each method and list.
	for _, name := range names {
		f := v.GetObj(mathObj.Obj(), v.Atoms.Intern(name))
		nd := v.Obj(f.Obj()).Native()
		if nd == nil || nd.Fast == nil || !nd.BorrowsArgs {
			t.Fatalf("Math.%s has no borrowing fast path", name)
		}
		accepted := 0
		for _, args := range lists {
			// A binary method declines fewer than two arguments to its host.
			var got jsvm.Value
			if !nd.Fast(v, mathObj, args, &got) {
				continue
			}
			accepted++
			want, err := nd.Host(v, mathObj, args, f.Obj())
			if err != nil {
				t.Fatalf("Math.%s host: %v", name, err)
			}
			same := got.Kind == want.Kind && (got.Num == want.Num && math.Signbit(got.Num) == math.Signbit(want.Num) || math.IsNaN(got.Num) && math.IsNaN(want.Num))
			if !same {
				t.Errorf("Math.%s%v: fast %v, host %v", name, args, got.Num, want.Num)
			}
		}
		if accepted < len(xs)*len(xs) {
			t.Errorf("Math.%s took its fast path for %d lists of numbers", name, accepted)
		}
	}
}
