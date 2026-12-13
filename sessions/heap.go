package sessions

// Heap stores all VM objects and incremental GC state.
type Heap struct {
	Objs        []Obj
	Marking     bool
	Phase       GCPhase
	SweepCursor int
	Debt        int
	LiveCount   int
	Used        int
}
