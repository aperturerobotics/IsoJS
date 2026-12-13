package syntax

// AssignExpr represents an assignment expression.
type AssignExpr struct {
	Op      TokenKind
	LeftPat Pat  // non-nil for destructuring assignment targets
	Left    Expr // non-nil for identifier/member targets
	Right   Expr
	Span    Span
}

func (n *AssignExpr) GetSpan() Span { return n.Span }

func (n *AssignExpr) exprNode() {}
