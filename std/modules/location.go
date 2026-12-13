package modules

// Location marks a 1-based line and column in source code.
type Location struct {
	// Line is the 1-based line.
	Line uint32
	// Column is the 1-based column.
	Column uint32
}
