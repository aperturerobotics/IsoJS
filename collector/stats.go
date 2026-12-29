// Package collector exposes heap accounting statistics backed by isojs/vm.
package collector

import (
	"math"

	"github.com/aperturerobotics/isojs/vm"
)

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
	// PausesNs holds each step duration clamped to math.MaxUint32.
	Steps uint64
	// GCNs is the total duration of collection steps in nanoseconds.
	GCNs uint64
	// PausesNs holds the duration of each step in nanoseconds.
	PausesNs []uint32
}

// HeapCounts returns live slot counts (objects, cells, strings, atoms) from v.
// A nil VM returns zero for all counts.
func HeapCounts(v *vm.Vm) (objects, cells, stringsCount, atoms uint64) {
	if v == nil {
		return 0, 0, 0, 0
	}
	return uint64(max(v.Heap.Live(), 0)),
		uint64(max(v.CellsLive(), 0)),
		uint64(max(v.Atoms.Live(), 0)),
		uint64(len(v.Atoms.AtomStrs))
}

// PublishStats stores the current live counts and raises the peak watermarks.
// It is a no-op on a nil receiver.
func (s *HeapStats) PublishStats(objects, cells, stringsCount, atoms uint64) {
	// Ignore calls on a nil stats receiver.
	if s == nil {
		return
	}

	// Copy current live counts.
	s.Objects = objects
	s.Cells = cells
	s.Strings = stringsCount
	s.Atoms = atoms

	// Raise peak watermarks monotonically.
	s.PeakObjects = max(s.PeakObjects, objects)
	s.PeakCells = max(s.PeakCells, cells)
	s.PeakStrings = max(s.PeakStrings, stringsCount)
	s.PeakAtoms = max(s.PeakAtoms, atoms)
}

// PublishFrom computes live counts from v with HeapCounts and publishes them
// via PublishStats. It is a no-op on a nil receiver.
func (s *HeapStats) PublishFrom(v *vm.Vm) {
	if s == nil {
		return
	}
	s.PublishStats(HeapCounts(v))
}

// RecordPause records one collection step lasting ns nanoseconds. The
// individual pause is clamped to math.MaxUint32 while GCNs keeps the full sum.
// It is a no-op on a nil receiver.
func (s *HeapStats) RecordPause(ns uint64) {
	if s == nil {
		return
	}
	s.Steps++
	s.GCNs += ns
	s.PausesNs = append(s.PausesNs, uint32(min(ns, math.MaxUint32)))
}
