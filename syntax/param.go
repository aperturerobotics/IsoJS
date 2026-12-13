package syntax

// Param represents a single function parameter (which may have a default or rest).
type Param struct {
	// Pat is the binding pattern.
	Pat Pat
	// Rest reports whether this is a rest parameter.
	Rest bool
	// Span is the source range covered by the node.
	Span Span
}
