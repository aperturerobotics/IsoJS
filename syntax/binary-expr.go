package syntax

// BinaryExpr represents a binary operator expression.
type BinaryExpr struct {
	Op    TokenKind
	Left  Expr
	Right Expr
	Span  Span
}

func (n *BinaryExpr) GetSpan() Span { return n.Span }

func (n *BinaryExpr) exprNode() {}
