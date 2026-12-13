package syntax

// UpdateExpr represents prefix or postfix ++ / --.
type UpdateExpr struct {
	// Op is ++ or --.
	Op TokenKind
	// Arg is the updated target.
	Arg Expr
	// Prefix reports whether the operator precedes the operand.
	Prefix bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *UpdateExpr) GetSpan() Span { return n.Span }

func (n *UpdateExpr) exprNode() {}
