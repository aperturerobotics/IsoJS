package syntax

// UnaryExpr represents a prefix unary operator.
type UnaryExpr struct {
	// Op is the operator token kind.
	Op TokenKind
	// Arg is the operand.
	Arg Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *UnaryExpr) GetSpan() Span { return n.Span }

func (n *UnaryExpr) exprNode() {}
