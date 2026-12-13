package core

// Location holds a 1-based line and column number.
type Location struct {
	// Line is the line number.
	Line uint32
	// Column is the column number.
	Column uint32
}
