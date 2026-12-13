package syntax

// YieldExpr represents yield or yield*.
type YieldExpr struct {
	// Arg is the yielded expression, or nil.
	Arg Expr
	// Delegate reports whether this is yield*.
	Delegate bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *YieldExpr) GetSpan() Span { return n.Span }

func (n *YieldExpr) exprNode() {}
