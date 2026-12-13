package syntax

// AssignExpr represents an assignment expression.
type AssignExpr struct {
	// Op is the assignment operator token kind.
	Op TokenKind
	// LeftPat is the destructuring pattern target, or nil. Non-nil for destructuring assignment targets.
	LeftPat Pat
	// Left is the assignment target expression, or nil when LeftPat is set. Non-nil for identifier/member targets.
	Left Expr
	// Right is the assigned value.
	Right Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *AssignExpr) GetSpan() Span { return n.Span }

func (n *AssignExpr) exprNode() {}
