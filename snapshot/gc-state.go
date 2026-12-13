package snapshot

// GCState tracks garbage collector limits and mark/free tables.
type GCState struct {
	ObjLimit  uint64
	CellLimit uint64
	MarkStack []uint32
	FreeList  []uint32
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
