package syntax

// LogicalExpr represents a short-circuiting logical expression (&&, ||, ??).
type LogicalExpr struct {
	// Op is the operator token kind.
	Op TokenKind
	// Left is the left-hand operand.
	Left Expr
	// Right is the right-hand operand.
	Right Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *LogicalExpr) GetSpan() Span { return n.Span }

func (n *LogicalExpr) exprNode() {}
