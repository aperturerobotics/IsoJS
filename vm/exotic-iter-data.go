package vm

// ExoticIterData is the cursor of a live iterator over an array or byte view.
type ExoticIterData struct {
	// Target is the array or byte view being iterated.
	Target Id
	// Pos is the next element index to produce.
	Pos int
	// Kind selects keys, values, or entries.
	Kind IterKind
	// Str marks a string's iterator, whose Target holds its code points.
	Str bool
}
