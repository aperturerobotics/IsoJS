package syntax

// Param represents a single function parameter (which may have a default or rest).
type Param struct {
	Pat  Pat
	Rest bool
	Span Span
}
