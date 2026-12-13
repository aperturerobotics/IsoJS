package modules

// Location marks a 1-based line and column in source code.
type Location struct {
	Line   uint32
	Column uint32
}
