package collector

import "unsafe"

// SlotID constrains integer types usable as flat-arena free-list slot indices.
type SlotID interface {
	~uint32 | ~int | ~uint
}

// startListTrim takes ownership of freeList and prepares an incremental trim of arenaLen slots.
func startListTrim[T SlotID](freeList *[]T, arenaLen int) ListTrim[T] {
	// Move the existing free list into old so allocations and rebuilding stay partitioned.
	old := *freeList
	*freeList = nil
	n := len(old)
	return ListTrim[T]{
		old:      old,
		front:    0,
		back:     n,
		lo:       arenaLen,
		hi:       arenaLen,
		scanning: true,
		free:     n,
	}
}

// auxTrimKind discriminates stages of the budgeted post-sweep auxiliary trim state machine.
type auxTrimKind uint8

const (
	auxDropGrow auxTrimKind = iota
	auxGrow
	auxBufs
	auxAtoms
	auxCells
	auxWtf
	auxShrink
)

// auxTrim tracks budgeted post-sweep cleanup of Strings and closure cells.
type auxTrim struct {
	kind     auxTrimKind
	dropAt   int
	dropLive int
	grow     ListTrim[int]
	bufs     ListTrim[StrId]
	atoms    ListTrim[Atom]
	cells    ListTrim[uint32]
	wtf      ListTrim[uint32]
	shrinkAt uint8
}

func (a *auxTrim) heapBytes() int {
	// Sum the struct size plus any active ListTrim backing slice.
	inner := 0
	switch a.kind {
	case auxGrow:
		inner = sliceBytes(a.grow.old)
	case auxBufs:
		inner = sliceBytes(a.bufs.old)
	case auxAtoms:
		inner = sliceBytes(a.atoms.old)
	case auxCells:
		inner = sliceBytes(a.cells.old)
	case auxWtf:
		inner = sliceBytes(a.wtf.old)
	}
	return int(unsafe.Sizeof(*a)) + inner
}

// trim tracks incremental heap tail chunk reclamation and object free-list rebuilding.
type trim struct {
	old      []Id
	front    int
	back     int
	lo       int
	hi       int
	scanning bool
	postAux  bool
	free     int
}

func (t *trim) take(free *[]Id, color []uint8) (Id, bool) {
	// Reuse from old[front:back] first so the lowest freed slots are claimed first.
	for t.front < t.back {
		id := t.old[t.front]
		t.front++
		if int(id) < t.lo && int(id) < len(color) && color[id] == ColorFree {
			t.free--
			return id, true
		}
	}

	// Otherwise pop from the rebuilt free list or claim the bottom of [lo, hi).
	var id Id
	if n := len(*free); n > 0 {
		id = (*free)[n-1]
		*free = (*free)[:n-1]
	} else if t.lo < t.hi {
		t.scanning = false
		id = Id(t.lo)
		t.lo++
	} else {
		return 0, false
	}
	t.free--
	return id, true
}

// Gc holds collector state for heap objects and closure cells.
// String collector state lives in StrGc inside Strings.
type Gc struct {
	phase      Phase
	shrinkMode ShrinkMode
	// ObjLimit is the object count below which allocation appends without polling
	// the collector.
	ObjLimit int
	// CellLimit is the cell count below which allocation appends without polling
	// the collector.
	CellLimit    int
	free         []Id
	cellFree     []uint32
	cellColor    []uint8
	trigger      int
	live         int
	debt         int
	requested    bool
	ownsSuspend  bool
	objSweepAt   int
	objSweepEnd  int
	cellSweepAt  int
	cellSweepEnd int
	trim         *trim
	weak         *Weak
	made         []Id
	recording    bool
}

// New constructs a fresh Gc in PhaseIdle with initial compute-mode limits.
func New() *Gc {
	limit := FirstLimit()
	return &Gc{
		phase:      PhaseIdle,
		shrinkMode: ShrinkCompute,
		ObjLimit:   limit,
		CellLimit:  limit,
		trigger:    limit,
	}
}

// Phase returns the current GC phase.
func (g *Gc) Phase() Phase {
	return g.phase
}

// FreeLen returns the total number of free object slots across free and any active trim.
func (g *Gc) FreeLen() int {
	if g.trim != nil {
		return g.trim.free
	}
	return len(g.free)
}

// CellFreeLen returns the number of free closure cell slots.
func (g *Gc) CellFreeLen() int {
	return len(g.cellFree)
}

// TableBytes returns bytes reserved by GC free lists, cell colors, and active scratch tables.
func (g *Gc) TableBytes() int {
	// Accumulate core slices first, then optional active trim/weak/made tables.
	bytes := sliceBytes(g.free) + sliceBytes(g.cellFree) + sliceBytes(g.cellColor)
	if g.trim != nil {
		bytes += int(unsafe.Sizeof(*g.trim)) + sliceBytes(g.trim.old)
	}
	if g.weak != nil {
		bytes += int(unsafe.Sizeof(*g.weak)) +
			sliceBytes(g.weak.tables) +
			sliceBytes(g.weak.waiting) +
			sliceBytes(g.weak.parked) +
			sliceBytes(g.weak.released)
	}
	if g.recording {
		bytes += sliceBytes(g.made)
	}
	return bytes
}

// RecordMade starts recording reused object IDs and returns any outer recording in progress.
func (g *Gc) RecordMade() ([]Id, bool) {
	// Swap in a fresh made list and report the one it replaces and whether
	// recording was on.
	outer := g.made
	wasRecording := g.recording
	g.made = nil
	g.recording = true
	return outer, wasRecording
}

// Made finishes recording reused object IDs, restores any outer recording, and returns the recorded IDs.
func (g *Gc) Made(outer []Id, wasRecording bool) []Id {
	res := g.made
	g.made = outer
	g.recording = wasRecording
	return res
}

// DisownSuspend marks that another subsystem now owns the pending suspend request.
func (g *Gc) DisownSuspend() {
	g.ownsSuspend = false
}

// OwnsSuspend reports whether the collector is the sole owner of suspend_wanted.
func (g *Gc) OwnsSuspend() bool {
	return g.ownsSuspend
}

// shrinkVecTarget returns max(2*length, floor).
func shrinkVecTarget(length, floor int) int {
	return max(length*2, floor)
}

// shouldShrinkVec reports whether a slice with length/capacity qualifies for 4x hysteresis shrinking.
func shouldShrinkVec(length, capacity, floor int) bool {
	return capacity > shrinkVecTarget(length, floor) && length*4 <= capacity
}

// tryShrinkVec shrinks *s toward max(2*len, floor) under 4x hysteresis, at most one shrink per step.
func tryShrinkVec[T any](s *[]T, floor int, work *int, budget int, shrunk *bool) bool {
	// Skip slices that do not meet the 4x hysteresis threshold.
	length, capacity := len(*s), cap(*s)
	if !shouldShrinkVec(length, capacity, floor) {
		return true
	}
	if *shrunk || (*work > 0 && *work+length >= budget) {
		return false
	}

	// Copy the slice into a smaller backing array and record the work done.
	target := shrinkVecTarget(length, floor)
	next := make([]T, length, target)
	copy(next, *s)
	*s = next
	*work += max(length, 1)
	*shrunk = true
	return true
}

// shrinkMapTarget returns max(2*length, MapShrinkMin).
func shrinkMapTarget(length int) int {
	return max(length*2, MapShrinkMin)
}

// shouldShrinkMap reports whether an interner map with tracked peak capacity should be rebuilt smaller.
func shouldShrinkMap(length, trackedCap int) bool {
	return trackedCap > MapShrinkFloor && trackedCap > shrinkMapTarget(length) && length*4 <= trackedCap
}

// shouldTrimTail reports whether an arena qualifies for tail truncation.
func shouldTrimTail(capacity, length, live, floor, base int, lastFree bool) bool {
	return capacity > floor && live*4 <= capacity && length > base && lastFree
}

// GrowArena ensures room in a flat arena slice, growing small slices by 25% (min 64)
// and doubling large slices (>= ArenaMoveFrom) into a fresh backing array.
func GrowArena[T any](s *[]T) {
	// Choose quarter growth for small arenas and doubling for large ones.
	n := len(*s)
	var newCap int
	if n < ArenaMoveFrom {
		newCap = n + max(n/4, 64)
	} else {
		newCap = n * 2
	}
	next := make([]T, n, newCap)
	copy(next, *s)
	*s = next
}

// reusedColor computes the color of a reused slot during the active GC phase.
func reusedColor(phase Phase, id, sweptTo int, marked uint8) uint8 {
	switch phase {
	case PhaseIdle:
		return ColorWhite
	case PhaseMark:
		return marked
	case PhaseSweep:
		if id < sweptTo {
			return ColorWhite
		}
		return ColorBlack
	default:
		return ColorWhite
	}
}
