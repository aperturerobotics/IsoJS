package syntax

// BinaryExpr represents a binary operator expression.
type BinaryExpr struct {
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
func (n *BinaryExpr) GetSpan() Span { return n.Span }

func (n *BinaryExpr) exprNode() {}
