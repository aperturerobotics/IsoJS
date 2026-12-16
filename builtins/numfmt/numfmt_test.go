package numfmt

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestToExponentialAndToPrecision(t *testing.T) {
	// Verify ToExponential for zero, negative zero, shortest, and fixed fractions.
	if got := ToExponential(0, -1); got != "0e+0" {
		t.Fatalf("got %q", got)
	}
	if got := ToExponential(math.Copysign(0, -1), 2); got != "0.00e+0" {
		t.Fatalf("got %q", got)
	}
	if got := ToExponential(123.456, 2); got != "1.23e+2" {
		t.Fatalf("got %q", got)
	}
	if got := ToExponential(-0.0045, -1); got != "-4.5e-3" {
		t.Fatalf("got %q", got)
	}

	// Verify ToPrecision fixed vs exponential cutoff at e < -6 and e >= p.
	if got := ToPrecision(123.456, 5); got != "123.46" {
		t.Fatalf("got %q", got)
	}
	if got := ToPrecision(123.456, 2); got != "1.2e+2" {
		t.Fatalf("got %q", got)
	}
	if got := ToPrecision(0.000001, 2); got != "0.0000010" {
		t.Fatalf("got %q", got)
	}
	if got := ToPrecision(0.0000001, 2); got != "1.0e-7" {
		t.Fatalf("got %q", got)
	}
}

func TestToRadix(t *testing.T) {
	// Verify special values, integers, fractions, and large integers beyond 2^53.
	if got := ToRadix(math.NaN(), 16); got != "NaN" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(math.Inf(-1), 2); got != "-Infinity" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(255, 16); got != "ff" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(-0.5, 2); got != "-0.1" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(0.1, 16); got != "0.1999999999999a" {
		t.Fatalf("got %q", got)
	}
	if got := ToRadix(math.Ldexp(1, 60), 16); got != "1000000000000000" {
		t.Fatalf("got %q", got)
	}
}

// TestToRadixIntegersMatchDigits formats integers below 2^53 in every radix,
// signed and with a fraction, and checks the strconv integer part against
// integerDigits spelled with digitChar.
func TestToRadixIntegersMatchDigits(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	for i := range 4000 {
		n := float64(rng.Uint64N(1 << 53))
		if i%4 == 0 {
			n = float64(i)
		}
		for radix := uint32(2); radix <= 36; radix++ {
			var want []byte
			for _, d := range integerDigits(n, radix) {
				want = append(want, digitChar(d))
			}
			if got := ToRadix(n, radix); got != string(want) {
				t.Fatalf("%v radix %d: got %q, want %q", n, radix, got, want)
			}
			if got := ToRadix(-n, radix); n != 0 && got != "-"+string(want) {
				t.Fatalf("-%v radix %d: got %q", n, radix, got)
			}
			if n < 1<<40 {
				got := ToRadix(n+0.5, radix)
				if !strings.HasPrefix(got, string(want)+".") {
					t.Fatalf("%v.5 radix %d: got %q", n, radix, got)
				}
			}
		}
	}
}
