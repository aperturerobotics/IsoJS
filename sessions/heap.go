package sessions

// Heap stores all VM objects and incremental GC state.
type Heap struct {
	// Objs is every object slot, indexed by object id.
	Objs []Obj
	// Marking is set while a collection is marking, so new objects start marked.
	Marking bool
	// Phase is the phase of the collection in progress.
	Phase GCPhase
	// SweepCursor is the next slot the sweep will visit.
	SweepCursor int
	// Debt is the allocations since the last collection finished.
	Debt int
	// LiveCount is the objects that have not been freed.
	LiveCount int
	// Used is the objects ever allocated, which only grows.
	Used int
}
