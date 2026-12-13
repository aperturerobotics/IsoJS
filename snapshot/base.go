package snapshot

// Base records the built-in object, string, atom, cell, and host function counts
// created by a fresh VM before user code executes.
type Base struct {
	// Heap is the number of heap objects in the baseline.
	Heap int
	// Bufs is the number of string buffers in the baseline.
	Bufs int
	// Atoms is the number of interned atoms in the baseline.
	Atoms int
	// Cells is the number of variable cells in the baseline.
	Cells int
	// Functions is the number of host functions registered in the baseline.
	Functions int
}

func (b Base) toJSON() []any {
	return []any{
		float64(b.Heap),
		float64(b.Bufs),
		float64(b.Atoms),
		float64(b.Cells),
		float64(b.Functions),
	}
}
