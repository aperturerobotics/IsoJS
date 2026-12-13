package snapshot

// GCState tracks garbage collector limits and mark/free tables.
type GCState struct {
	// ObjLimit is the heap length below which allocation appends without collecting.
	ObjLimit uint64
	// CellLimit is the cell table length below which allocation appends without collecting.
	CellLimit uint64
	// MarkStack is the pending work list of the mark phase.
	MarkStack []uint32
	// FreeList holds heap indices available for reuse.
	FreeList []uint32
}

// Clone copies the GCState.
func (g GCState) Clone() GCState {
	return GCState{
		ObjLimit:  g.ObjLimit,
		CellLimit: g.CellLimit,
		MarkStack: append([]uint32(nil), g.MarkStack...),
		FreeList:  append([]uint32(nil), g.FreeList...),
	}
}
