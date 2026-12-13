// Package collector implements an incremental tri-color mark-sweep garbage
// collector with Yuasa snapshot-at-the-beginning write barriers, Hayes
// ephemeron WeakMap/WeakSet tracing, chunked heap storage, and incremental
// post-spike trimming.
package collector

import (
	"os"
	"sync"
	"sync/atomic"
)

// Object, cell, and string mark colors.
const (
	ColorWhite uint8 = 0
	ColorGrey  uint8 = 1
	ColorBlack uint8 = 2
	ColorFree  uint8 = 3
)

// Collector pacing and memory-management thresholds.
const (
	// First is the slot count at which the first compute-paced cycle starts.
	First = 64 * 1024
	// Floor is the minimum headroom left after a compute-paced cycle.
	Floor = 64 * 1024
	// IdleRoom is the minimum new-slot delta that triggers an idle collection.
	IdleRoom = 8 * 1024
	// IdleMax is the maximum used-slot count for running a whole idle cycle.
	IdleMax = 256 * 1024
	// Step is the number of allocations between incremental collector steps.
	Step = 256
	// Mul is the work units performed per allocation.
	Mul = 128
	// MaxWork caps the work units in a single incremental step.
	MaxWork = 64 * 1024
	// FreeWork accounts for allocator work when freeing a slot's contents.
	FreeWork = 16
	// TrimChunks caps heap chunks freed per trim step.
	TrimChunks = 8
	// MoveWork accounts for moving a free slot during free-list rebuilding.
	MoveWork = 4
	// WeakDelete accounts for deleting a dead entry from a weak table.
	WeakDelete = 4
	// ArenaRetire is the short-string shared buffer byte threshold for retirement.
	ArenaRetire = 64 * 1024
	// Chunk is the number of bulk slots traced per incremental step.
	Chunk = 4096
	// StressChunk is the bulk trace chunk size in stress mode.
	StressChunk = 3
	// StressWork is the minimum work units per step in stress mode.
	StressWork = 64

	// HeapChunkBits and HeapChunk define the fixed chunk size (1,024 objects).
	HeapChunkBits = 10
	HeapChunk     = 1 << HeapChunkBits
	HeapChunkMask = HeapChunk - 1

	// ArenaMoveFrom is the length at which flat arenas double into a fresh slice.
	ArenaMoveFrom = 4096
	// FullRoom is the minimum chunk headroom retained on explicit full collections.
	FullRoom = HeapChunk / 4
	// ArenaShrinkFloor is the normal auxiliary arena shrink capacity floor.
	ArenaShrinkFloor = 4096
	// FullAuxShrinkFloor is the tighter auxiliary shrink floor for full collections.
	FullAuxShrinkFloor = 1024
	// MapShrinkFloor is the interner map capacity threshold for shrinking.
	MapShrinkFloor = 1024
	// MapShrinkMin is the minimum target capacity when shrinking the interner map.
	MapShrinkMin = 448
	// GrowShrinkFloor is the capacity floor for shared string buffer slices.
	GrowShrinkFloor = 64
	// AuxShrinkCount is the number of auxiliary structures visited in AuxShrink.
	AuxShrinkCount uint8 = 18

	// Sentinel identifiers for absent atom and non-shared string buffers.
	NoAtom Atom   = ^Atom(0)
	NoGrow uint32 = ^uint32(0)

	// Hard arena occupancy limits used by live-session exit pacing.
	MaxObjects = 1 << 22
	MaxStrings = 1 << 22
)

// Id identifies an object slot in Heap.
type Id uint32

// StrId identifies a string slot in Strings.
type StrId uint32

// Atom identifies an interned property-name atom.
type Atom uint32

// Phase represents the active collector phase.
type Phase uint8

const (
	// PhaseIdle means no collection cycle is active.
	PhaseIdle Phase = iota
	// PhaseMark covers marking (Heap.Marking == true) and weak-table sweeping (Heap.Marking == false).
	PhaseMark
	// PhaseSweep frees unreachable atoms, objects, cells, and strings, then trims sparse arenas.
	PhaseSweep
)

// ShrinkMode selects the post-sweep headroom and auxiliary shrink floor policy.
// It upgrades monotonically during an active cycle (ShrinkCompute < ShrinkIdle < ShrinkFull).
type ShrinkMode uint8

const (
	ShrinkCompute ShrinkMode = iota
	ShrinkIdle
	ShrinkFull
)

// SparseBudget returns the minimum chunk slot budget (live + headroom) needed
// to keep trailing heap chunks instead of running Trim.
func (m ShrinkMode) SparseBudget(live int) int {
	var headroom int
	switch m {
	case ShrinkCompute:
		headroom = max(live, Floor) * 2
	case ShrinkIdle:
		headroom = max(live, IdleRoom) + HeapChunk
	case ShrinkFull:
		headroom = max(live/2, FullRoom)
	}
	return live + headroom
}

// AuxFloor returns the capacity floor below which auxiliary slice shrinking is skipped.
func (m ShrinkMode) AuxFloor() int {
	if m == ShrinkFull {
		return FullAuxShrinkFloor
	}
	return ArenaShrinkFloor
}

// Upgrade raises the shrink mode monotonically.
func (m *ShrinkMode) Upgrade(next ShrinkMode) {
	if next > *m {
		*m = next
	}
}

var (
	stressOnce     sync.Once
	stressEnv      bool
	stressOverride atomic.Int32 // 0 = env, 1 = force off, 2 = force on
)

// Stress reports whether GC stress mode is enabled (ISOJS_GC_STRESS=1).
func Stress() bool {
	switch stressOverride.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	stressOnce.Do(func() {
		stressEnv = os.Getenv("ISOJS_GC_STRESS") == "1"
	})
	return stressEnv
}

// SetStressForTest overrides Stress() in tests; pass nil to restore env behavior.
func SetStressForTest(on *bool) {
	if on == nil {
		stressOverride.Store(0)
	} else if *on {
		stressOverride.Store(2)
	} else {
		stressOverride.Store(1)
	}
}

// FirstLimit returns the initial allocation limit before the first cycle starts.
func FirstLimit() int {
	if Stress() {
		return 0
	}
	return First
}

// RefKind discriminates collector references.
type RefKind uint8

const (
	RefObj RefKind = iota
	RefStr
	RefAtom
	RefCell
)

// Ref is a typed reference traced by the collector.
type Ref struct {
	Kind RefKind
	ID   uint32
}

// ObjRef constructs an object Ref.
func ObjRef(id Id) Ref { return Ref{Kind: RefObj, ID: uint32(id)} }

// StrRef constructs a string Ref.
func StrRef(id StrId) Ref { return Ref{Kind: RefStr, ID: uint32(id)} }

// AtomRef constructs an atom Ref.
func AtomRef(a Atom) Ref { return Ref{Kind: RefAtom, ID: uint32(a)} }

// CellRef constructs a closure cell Ref.
func CellRef(c uint32) Ref { return Ref{Kind: RefCell, ID: c} }

// ValueKind discriminates runtime values stored in objects, cells, and weak tables.
type ValueKind uint8

const (
	ValueUndef ValueKind = iota
	ValueNum
	ValueObj
	ValueStr
	ValueBig
)

// UndefValue returns an undefined Value.
func UndefValue() Value { return Value{Kind: ValueUndef} }

// ObjValue constructs an object Value.
func ObjValue(id Id) Value { return Value{Kind: ValueObj, ID: uint32(id)} }

// StrValue constructs a string Value.
func StrValue(id StrId) Value { return Value{Kind: ValueStr, ID: uint32(id)} }

// BigValue constructs a BigInt Value; onHeap indicates whether ID refers to a Heap object.
func BigValue(id Id, onHeap bool) Value { return Value{Kind: ValueBig, ID: uint32(id), OnHeap: onHeap} }

// ObjKind identifies the storage kind of a heap object.
type ObjKind uint8

const (
	KindOrdinary ObjKind = iota
	KindStorage
	KindWeakMap
	KindWeakSet
)

func visitValue(v Value, visit func(Ref)) {
	switch v.Kind {
	case ValueObj:
		visit(ObjRef(Id(v.ID)))
	case ValueBig:
		if v.OnHeap {
			visit(ObjRef(Id(v.ID)))
		}
	case ValueStr:
		visit(StrRef(StrId(v.ID)))
	}
}
