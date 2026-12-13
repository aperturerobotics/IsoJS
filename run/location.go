package run

// Location is a 1-based line and UTF-16 column.
type Location struct {
	Line   uint32
	Column uint32
}
