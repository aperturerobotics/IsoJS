package collector

import (
	"math"
	"testing"
)

// heapWith returns a heap holding n zero-valued object slots.
func heapWith(n int) *Heap {
	h := WithCapacity(n)
	for range n {
		h.Push(Obj{})
	}
	return h
}

// gcWithFree returns a Gc whose object and cell free lists have the given lengths.
func gcWithFree(objFree, cellFree int) *Gc {
	g := New()
	for i := range objFree {
		g.free = append(g.free, Id(i))
	}
	for i := range cellFree {
		g.cellFree = append(g.cellFree, uint32(i))
	}
	return g
}

func TestCellFreeLen(t *testing.T) {
	g := New()
	if got := g.CellFreeLen(); got != 0 {
		t.Fatalf("CellFreeLen on fresh Gc = %d, want 0", got)
	}
	g = gcWithFree(0, 3)
	if got := g.CellFreeLen(); got != 3 {
		t.Fatalf("CellFreeLen = %d, want 3", got)
	}
}

func TestHeapCounts(t *testing.T) {
	tests := []struct {
		name                                              string
		heap                                              *Heap
		gc                                                *Gc
		cellsLen, bufsLen, bufsFree, atomStrLen, atomFree int
		wantObjects, wantCells, wantStrings, wantAtoms    uint64
	}{
		{
			name: "live minus free",
			heap: heapWith(10), gc: gcWithFree(4, 2),
			cellsLen: 7, bufsLen: 9, bufsFree: 3, atomStrLen: 5, atomFree: 1,
			wantObjects: 6, wantCells: 5, wantStrings: 6, wantAtoms: 4,
		},
		{
			name:     "nil heap and gc",
			cellsLen: 4, bufsLen: 2, atomStrLen: 3, atomFree: 3,
			wantObjects: 0, wantCells: 4, wantStrings: 2, wantAtoms: 0,
		},
		{
			name:        "nil gc counts no frees",
			heap:        heapWith(5),
			cellsLen:    2,
			wantObjects: 5, wantCells: 2,
		},
		{
			name:        "nil heap with free objects saturates",
			gc:          gcWithFree(3, 0),
			wantObjects: 0,
		},
		{
			name: "free exceeds total saturates",
			heap: heapWith(2), gc: gcWithFree(5, 9),
			cellsLen: 3, bufsLen: 1, bufsFree: 4, atomStrLen: 0, atomFree: 2,
			wantObjects: 0, wantCells: 0, wantStrings: 0, wantAtoms: 0,
		},
		{
			name: "empty",
			heap: WithCapacity(0), gc: New(),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, c, s, a := HeapCounts(tc.heap, tc.gc, tc.cellsLen, tc.bufsLen, tc.bufsFree, tc.atomStrLen, tc.atomFree)
			if o != tc.wantObjects || c != tc.wantCells || s != tc.wantStrings || a != tc.wantAtoms {
				t.Fatalf("HeapCounts = (%d, %d, %d, %d), want (%d, %d, %d, %d)",
					o, c, s, a, tc.wantObjects, tc.wantCells, tc.wantStrings, tc.wantAtoms)
			}
		})
	}
}

func TestPublishStatsPeaksHold(t *testing.T) {
	var s HeapStats
	s.PublishStats(5, 6, 7, 8)
	s.PublishStats(10, 3, 12, 1)
	// Simulate frees: counts drop but peaks stay at their high points.
	s.PublishStats(2, 1, 4, 0)

	want := HeapStats{
		Objects: 2, Cells: 1, Strings: 4, Atoms: 0,
		PeakObjects: 10, PeakCells: 6, PeakStrings: 12, PeakAtoms: 8,
	}
	if s.Objects != want.Objects || s.Cells != want.Cells || s.Strings != want.Strings || s.Atoms != want.Atoms {
		t.Fatalf("live = (%d, %d, %d, %d), want (%d, %d, %d, %d)",
			s.Objects, s.Cells, s.Strings, s.Atoms, want.Objects, want.Cells, want.Strings, want.Atoms)
	}
	if s.PeakObjects != want.PeakObjects || s.PeakCells != want.PeakCells || s.PeakStrings != want.PeakStrings || s.PeakAtoms != want.PeakAtoms {
		t.Fatalf("peaks = (%d, %d, %d, %d), want (%d, %d, %d, %d)",
			s.PeakObjects, s.PeakCells, s.PeakStrings, s.PeakAtoms,
			want.PeakObjects, want.PeakCells, want.PeakStrings, want.PeakAtoms)
	}
	if s.Steps != 0 || s.GCNs != 0 || len(s.PausesNs) != 0 {
		t.Fatalf("PublishStats touched pause accounting: %+v", s)
	}
}

func TestPublishFrom(t *testing.T) {
	var s HeapStats
	h := heapWith(8)
	g := New()

	// Everything live.
	s.PublishFrom(h, g, 4, 6, 0, 3, 0)
	if s.Objects != 8 || s.Cells != 4 || s.Strings != 6 || s.Atoms != 3 {
		t.Fatalf("after first publish: %+v", s)
	}

	// Free some slots; live counts drop, peaks hold.
	g.free = append(g.free, 1, 2, 3)
	g.cellFree = append(g.cellFree, 0)
	s.PublishFrom(h, g, 4, 6, 5, 3, 2)
	if s.Objects != 5 || s.Cells != 3 || s.Strings != 1 || s.Atoms != 1 {
		t.Fatalf("after frees live = (%d, %d, %d, %d), want (5, 3, 1, 1)", s.Objects, s.Cells, s.Strings, s.Atoms)
	}
	if s.PeakObjects != 8 || s.PeakCells != 4 || s.PeakStrings != 6 || s.PeakAtoms != 3 {
		t.Fatalf("peaks = (%d, %d, %d, %d), want (8, 4, 6, 3)", s.PeakObjects, s.PeakCells, s.PeakStrings, s.PeakAtoms)
	}

	// Grow past the old peak; peaks rise.
	h.Push(Obj{})
	h.Push(Obj{})
	g.free = g.free[:0]
	s.PublishFrom(h, g, 4, 6, 5, 3, 2)
	if s.Objects != 10 || s.PeakObjects != 10 {
		t.Fatalf("after growth objects=%d peak=%d, want 10/10", s.Objects, s.PeakObjects)
	}

	// Nil heap and gc are tolerated.
	s.PublishFrom(nil, nil, 0, 0, 0, 0, 0)
	if s.Objects != 0 || s.PeakObjects != 10 {
		t.Fatalf("after nil publish objects=%d peak=%d, want 0/10", s.Objects, s.PeakObjects)
	}
}

func TestRecordPause(t *testing.T) {
	var s HeapStats
	s.RecordPause(100)
	s.RecordPause(0)
	s.RecordPause(250)
	if s.Steps != 3 || s.GCNs != 350 {
		t.Fatalf("Steps=%d GCNs=%d, want 3/350", s.Steps, s.GCNs)
	}
	want := []uint32{100, 0, 250}
	if len(s.PausesNs) != len(want) {
		t.Fatalf("PausesNs = %v, want %v", s.PausesNs, want)
	}
	for i := range want {
		if s.PausesNs[i] != want[i] {
			t.Fatalf("PausesNs = %v, want %v", s.PausesNs, want)
		}
	}
}

func TestRecordPauseClamps(t *testing.T) {
	var s HeapStats
	big := uint64(math.MaxUint32) + 12345
	s.RecordPause(math.MaxUint32)
	s.RecordPause(big)
	if s.Steps != 2 {
		t.Fatalf("Steps = %d, want 2", s.Steps)
	}
	// GCNs keeps the unclamped total.
	if wantNs := uint64(math.MaxUint32) + big; s.GCNs != wantNs {
		t.Fatalf("GCNs = %d, want %d", s.GCNs, wantNs)
	}
	if s.PausesNs[0] != math.MaxUint32 || s.PausesNs[1] != math.MaxUint32 {
		t.Fatalf("PausesNs = %v, want both clamped to MaxUint32", s.PausesNs)
	}
}

func TestNilHeapStatsReceiver(t *testing.T) {
	var s *HeapStats
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("nil receiver panicked: %v", r)
		}
	}()
	s.PublishStats(1, 2, 3, 4)
	s.PublishFrom(heapWith(3), New(), 1, 1, 0, 1, 0)
	s.PublishFrom(nil, nil, 0, 0, 0, 0, 0)
	s.RecordPause(42)
	s.RecordPause(math.MaxUint64)
}
