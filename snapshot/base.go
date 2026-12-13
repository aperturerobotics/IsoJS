package snapshot

// Base records the built-in object, string, atom, cell, and host function counts
// created by a fresh VM before user code executes.
type Base struct {
	Heap      int
	Bufs      int
	Atoms     int
	Cells     int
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
