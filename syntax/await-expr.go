package syntax

// AwaitExpr represents await arg.
type AwaitExpr struct {
	// Arg is the awaited expression.
	Arg Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *AwaitExpr) GetSpan() Span { return n.Span }

func (n *AwaitExpr) exprNode() {}
