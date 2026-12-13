package foundation

// Location holds a 1-based line and column in program source.
type Location struct {
	// Line is the line number of the location.
	Line uint32
	// Column is the column within the line.
	Column uint32
}
