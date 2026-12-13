package run

// Location is a 1-based line and UTF-16 column.
type Location struct {
	// Line is the 1-based line.
	Line uint32
	// Column is the 1-based UTF-16 column.
	Column uint32
}
