package collector

import "math"

// HeapStats is a snapshot of heap accounting: live and peak slot counts of
// each kind, plus the cost of collection steps taken so far.
type HeapStats struct {
	// Objects is the number of live objects.
	Objects uint64
	// Cells is the number of live cells.
	Cells uint64
	// Strings is the number of live strings.
	Strings uint64
	// Atoms is the number of live atoms.
	Atoms uint64

	// PeakObjects is the most objects that were live at once.
	PeakObjects uint64
	// PeakCells is the most cells that were live at once.
	PeakCells uint64
	// PeakStrings is the most strings that were live at once.
	PeakStrings uint64
	// PeakAtoms is the most atoms that were live at once.
	PeakAtoms uint64

	// Steps counts collection steps; GCNs is their total duration and
	// PausesNs holds each step's duration clamped to math.MaxUint32.
	Steps uint64
	// GCNs is the total duration of collection steps in nanoseconds.
	GCNs uint64
	// PausesNs holds the duration of each step in nanoseconds.
	PausesNs []uint32
}

// HeapCounts returns live slot counts (objects, cells, strings, atoms) with
// freed slots left out. Each count subtracts its free total from its arena
// length, saturating at zero. A nil heap counts as zero objects and a nil gc
// as zero free objects and cells.
func HeapCounts(heap *Heap, gc *Gc, cellsLen, bufsLen, bufsFreeLen, atomStrLen, atomFreeLen int) (objects, cells, stringsCount, atoms uint64) {
	// Gather arena lengths and free totals for objects and cells.
	heapLen := 0
	if heap != nil {
		heapLen = heap.Len()
	}
	objFree, cellFree := 0, 0
	if gc != nil {
		objFree = gc.FreeLen()
		cellFree = gc.CellFreeLen()
	}

	// Subtract the free totals from the arena lengths, saturating at zero.
	objects = satSub(heapLen, objFree)
	cells = satSub(cellsLen, cellFree)
	stringsCount = satSub(bufsLen, bufsFreeLen)
	atoms = satSub(atomStrLen, atomFreeLen)
	return objects, cells, stringsCount, atoms
}

// satSub returns total-free as uint64, or zero when free exceeds total.
func satSub(total, free int) uint64 {
	if total <= free {
		return 0
	}
	return uint64(total - free)
}

// PublishStats stores the current live counts and raises the peak watermarks.
// Collectors call it just before freeing so peaks capture the high point.
// It is a no-op on a nil receiver.
func (s *HeapStats) PublishStats(objects, cells, stringsCount, atoms uint64) {
	// Copy current live counts when stats recording is enabled.
	if s == nil {
		return
	}
	s.Objects = objects
	s.Cells = cells
	s.Strings = stringsCount
	s.Atoms = atoms

	// Peaks only ever move up.
	s.PeakObjects = max(s.PeakObjects, objects)
	s.PeakCells = max(s.PeakCells, cells)
	s.PeakStrings = max(s.PeakStrings, stringsCount)
	s.PeakAtoms = max(s.PeakAtoms, atoms)
}

// PublishFrom computes live counts with HeapCounts and publishes them via
// PublishStats. It is a no-op on a nil receiver.
func (s *HeapStats) PublishFrom(heap *Heap, gc *Gc, cellsLen, bufsLen, bufsFreeLen, atomStrLen, atomFreeLen int) {
	if s == nil {
		return
	}
	s.PublishStats(HeapCounts(heap, gc, cellsLen, bufsLen, bufsFreeLen, atomStrLen, atomFreeLen))
}

// RecordPause records one collection step lasting ns nanoseconds. The
// individual pause is clamped to math.MaxUint32; GCNs keeps the full value.
// It is a no-op on a nil receiver.
func (s *HeapStats) RecordPause(ns uint64) {
	// Accumulate total pause duration and record the clamped step pause.
	if s == nil {
		return
	}
	s.Steps++
	s.GCNs += ns
	s.PausesNs = append(s.PausesNs, uint32(min(ns, math.MaxUint32)))
}
