package providers_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/providers"
)

func TestSystemClock(t *testing.T) {
	// Verify SystemClock returns a timestamp bracketed by host time.Now().
	before := time.Now().UnixMilli()
	got, err := (providers.SystemClock{}).NowMillis()
	after := time.Now().UnixMilli()
	if err != nil {
		t.Fatalf("SystemClock.NowMillis() unexpected error: %v", err)
	}
	if got < before || got > after {
		t.Errorf("SystemClock.NowMillis() = %d, want between %d and %d", got, before, after)
	}
}

func TestFixedClock(t *testing.T) {
	// Verify FixedClock supports read, Set, and positive/negative Advance.
	clk := providers.NewFixedClock(1000)
	got, err := clk.NowMillis()
	if err != nil || got != 1000 {
		t.Fatalf("initial NowMillis() = (%d, %v), want (1000, nil)", got, err)
	}

	if next := clk.Advance(250); next != 1250 {
		t.Fatalf("Advance(250) = %d, want 1250", next)
	}
	if got, _ := clk.NowMillis(); got != 1250 {
		t.Fatalf("after Advance(250), NowMillis() = %d, want 1250", got)
	}

	clk.Set(500)
	if got, _ := clk.NowMillis(); got != 500 {
		t.Fatalf("after Set(500), NowMillis() = %d, want 500", got)
	}

	if next := clk.Advance(-100); next != 400 {
		t.Fatalf("Advance(-100) = %d, want 400", next)
	}
}

func TestDisabledClock(t *testing.T) {
	// Verify DisabledClock always fails with ErrClockDisabled.
	got, err := (providers.DisabledClock{}).NowMillis()
	if got != 0 || !errors.Is(err, providers.ErrClockDisabled) {
		t.Fatalf("DisabledClock.NowMillis() = (%d, %v), want (0, ErrClockDisabled)", got, err)
	}
}

func TestSeededRandomDeterminismAndRange(t *testing.T) {
	// Verify identical seeds yield identical sequences and distinct seeds diverge.
	a := providers.NewSeededRandom(12345)
	b := providers.NewSeededRandom(12345)
	c := providers.NewSeededRandom(54321)

	allEqualToC := true
	for i := 0; i < 64; i++ {
		va, errA := a.NextFloat64()
		vb, errB := b.NextFloat64()
		vc, errC := c.NextFloat64()
		if errA != nil || errB != nil || errC != nil {
			t.Fatalf("unexpected errors: %v %v %v", errA, errB, errC)
		}
		if va != vb {
			t.Fatalf("iter %d: same seed produced different values: %v vs %v", i, va, vb)
		}
		if va < 0 || va >= 1 {
			t.Fatalf("iter %d: value %v out of range [0, 1)", i, va)
		}
		if va != vc {
			allEqualToC = false
		}
	}
	if allEqualToC {
		t.Fatal("distinct seeds produced identical sequences")
	}
}

func TestSeededRandomConcurrent(t *testing.T) {
	// Ensure concurrent calls to SeededRandom do not race and stay in range.
	rng := providers.NewSeededRandom(99)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 32; i++ {
				v, err := rng.NextFloat64()
				if err != nil || v < 0 || v >= 1 {
					t.Errorf("NextFloat64() = (%v, %v), want in [0, 1)", v, err)
				}
			}
		}()
	}
	wg.Wait()
}

func TestDisabledRandom(t *testing.T) {
	// Verify DisabledRandom always fails with ErrRandomDisabled.
	got, err := (providers.DisabledRandom{}).NextFloat64()
	if got != 0 || !errors.Is(err, providers.ErrRandomDisabled) {
		t.Fatalf("DisabledRandom.NextFloat64() = (%v, %v), want (0, ErrRandomDisabled)", got, err)
	}
}
