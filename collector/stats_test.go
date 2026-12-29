package collector

import (
	"math"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func TestHeapStatsFromVM(t *testing.T) {
	// Verify nil VM and nil receiver safety.
	if o, c, s, a := HeapCounts(nil); o != 0 || c != 0 || s != 0 || a != 0 {
		t.Fatalf("HeapCounts(nil) = (%d, %d, %d, %d), want zeros", o, c, s, a)
	}
	var nilStats *HeapStats
	nilStats.PublishStats(1, 2, 3, 4)
	nilStats.PublishFrom(nil)
	nilStats.RecordPause(10)

	// Publish real VM counts and verify peaks track upward.
	v := vm.NewDefault()
	var stats HeapStats
	stats.PublishFrom(v)
	baseObjs := stats.Objects
	baseStrs := stats.Strings

	// Allocate objects and strings on the real VM and re-publish.
	v.NewObject()
	v.NewObject()
	_ = v.StrVal("hello-collector-test")
	stats.PublishFrom(v)
	if stats.Objects < baseObjs+2 {
		t.Fatalf("Objects = %d, want >= %d", stats.Objects, baseObjs+2)
	}
	if stats.Strings < baseStrs+1 {
		t.Fatalf("Strings = %d, want >= %d", stats.Strings, baseStrs+1)
	}
	if stats.PeakObjects != stats.Objects || stats.PeakStrings != stats.Strings {
		t.Fatalf("peaks did not track: %+v", stats)
	}

	// Verify pause accumulation and clamping.
	stats.RecordPause(500)
	stats.RecordPause(uint64(math.MaxUint32) + 99)
	if stats.Steps != 2 || stats.GCNs != 500+uint64(math.MaxUint32)+99 {
		t.Fatalf("pause totals = %+v", stats)
	}
	if len(stats.PausesNs) != 2 || stats.PausesNs[0] != 500 || stats.PausesNs[1] != math.MaxUint32 {
		t.Fatalf("PausesNs = %v", stats.PausesNs)
	}
}
