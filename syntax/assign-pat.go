package syntax

// AssignPat represents "left = right" (default value in a destructuring pattern or parameter).
type AssignPat struct {
	// Left is the target pattern.
	Left Pat
	// Right is the default value expression.
	Right Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *AssignPat) GetSpan() Span { return n.Span }

func (n *AssignPat) patNode() {}
