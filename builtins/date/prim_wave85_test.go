package date

import "testing"

func BenchmarkPrimErrors(b *testing.B) {
	sym := Prim{Kind: PrimSym}
	big := Prim{Kind: PrimBig, Str: "123"}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = sym.Text()
		_, _ = sym.Number()
		_, _ = big.Number()
	}
}

// TestPrimErrorOwnership checks that callers can annotate errors independently.
func TestPrimErrorOwnership(t *testing.T) {
	sym := Prim{Kind: PrimSym}
	big := Prim{Kind: PrimBig}
	errors := func() [3]*LocaleError {
		_, text := sym.Text()
		_, number := sym.Number()
		_, bigint := big.Number()
		return [3]*LocaleError{text, number, bigint}
	}
	first := errors()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, e := range first {
			e.Message = "caller annotation"
		}
	}()
	second := errors()
	defer func() { <-done }()
	for i, e := range second {
		if e.Message == "caller annotation" || e == first[i] {
			t.Errorf("conversion %d reused the previous error", i)
		}
	}
}
