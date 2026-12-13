package foundation

import (
	"bytes"
	"encoding/binary"
	"sync"
	"testing"
)

func TestClockProviders(t *testing.T) {
	// SystemClock returns a positive timestamp and valid zone designation.
	var sys ClockProvider = SystemClock{}
	now, err := sys.NowMs()
	if err != nil || now <= 0 {
		t.Fatalf("SystemClock.NowMs() = (%v, %v)", now, err)
	}
	off, name := sys.UTCOffsetMs(now)
	if name == "" || off < -maxUTCOffsetMs || off > maxUTCOffsetMs {
		t.Fatalf("SystemClock.UTCOffsetMs() = (%v, %q)", off, name)
	}

	// FixedClockUTC returns fixed timestamp and UTC offset.
	var fixedUTC ClockProvider = FixedClockUTC(1700000000000)
	if ms, err := fixedUTC.NowMs(); err != nil || ms != 1700000000000 {
		t.Fatalf("FixedClockUTC.NowMs() = (%v, %v)", ms, err)
	}
	if off, name := fixedUTC.UTCOffsetMs(0); off != 0 || name != "UTC" {
		t.Fatalf("FixedClockUTC.UTCOffsetMs() = (%v, %q)", off, name)
	}

	// FixedClockWithOffset returns configured offset and designation.
	var fixedOff ClockProvider = FixedClockWithOffset(42, 3_600_000, "CET")
	if ms, err := fixedOff.NowMs(); err != nil || ms != 42 {
		t.Fatalf("FixedClockWithOffset.NowMs() = (%v, %v)", ms, err)
	}
	if off, name := fixedOff.UTCOffsetMs(999); off != 3_600_000 || name != "CET" {
		t.Fatalf("FixedClockWithOffset.UTCOffsetMs() = (%v, %q)", off, name)
	}

	// DisabledClock fails NowMs with its message while keeping UTC for UTCOffsetMs.
	var disabled ClockProvider = NewDisabledClock("clock disabled")
	if _, err := disabled.NowMs(); err == nil || err.Error() != "clock disabled" {
		t.Fatalf("DisabledClock.NowMs() err = %v, want %q", err, "clock disabled")
	}
	if off, name := disabled.UTCOffsetMs(123); off != 0 || name != "UTC" {
		t.Fatalf("DisabledClock.UTCOffsetMs() = (%v, %q)", off, name)
	}
}

func TestRandomProviders(t *testing.T) {
	// SystemRandom fills bytes and yields floats in [0, 1).
	var sys RandomProvider = SystemRandom{}
	buf := make([]byte, 16)
	if err := sys.FillBytes(buf); err != nil {
		t.Fatalf("SystemRandom.FillBytes() = %v", err)
	}
	f, err := sys.NextFloat64()
	if err != nil || f < 0 || f >= 1 {
		t.Fatalf("SystemRandom.NextFloat64() = (%v, %v)", f, err)
	}

	// SeededRandom produces identical byte streams for the same seed across non-aligned lengths.
	r1 := NewSeededRandom(123456789)
	r2 := NewSeededRandom(123456789)
	b1 := make([]byte, 19)
	b2 := make([]byte, 19)
	if err := r1.FillBytes(b1); err != nil {
		t.Fatalf("r1.FillBytes() = %v", err)
	}
	if err := r2.FillBytes(b2); err != nil {
		t.Fatalf("r2.FillBytes() = %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("SeededRandom not deterministic: %x != %x", b1, b2)
	}

	// Verify exact SplitMix64 first 64-bit output for seed 0 matches standard vector.
	r0 := NewSeededRandom(0)
	var first8 [8]byte
	if err := r0.FillBytes(first8[:]); err != nil {
		t.Fatalf("r0.FillBytes() = %v", err)
	}
	const wantSeed0First uint64 = 0xe220a8397b1dcdaf
	if got := binary.LittleEndian.Uint64(first8[:]); got != wantSeed0First {
		t.Fatalf("SplitMix64(0) first word = %#x, want %#x", got, wantSeed0First)
	}

	// Verify NextFloat64 matches the high-53-bit scaling of FillBytes.
	rA := NewSeededRandom(77)
	rB := NewSeededRandom(77)
	var raw [8]byte
	_ = rA.FillBytes(raw[:])
	wantF := float64(binary.LittleEndian.Uint64(raw[:])>>11) * (1.0 / float64(uint64(1)<<53))
	gotF, err := rB.NextFloat64()
	if err != nil || gotF != wantF || gotF < 0 || gotF >= 1 {
		t.Fatalf("NextFloat64() = (%v, %v), want %v", gotF, err, wantF)
	}

	// Verify concurrent FillBytes calls do not race.
	rc := NewSeededRandom(999)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var tmp [12]byte
			_ = rc.FillBytes(tmp[:])
		}()
	}
	wg.Wait()

	// DisabledRandom fails both FillBytes and NextFloat64 with its message.
	var dis RandomProvider = NewDisabledRandom("no random")
	if err := dis.FillBytes(buf); err == nil || err.Error() != "no random" {
		t.Fatalf("DisabledRandom.FillBytes() err = %v", err)
	}
	if _, err := dis.NextFloat64(); err == nil || err.Error() != "no random" {
		t.Fatalf("DisabledRandom.NextFloat64() err = %v", err)
	}
}
