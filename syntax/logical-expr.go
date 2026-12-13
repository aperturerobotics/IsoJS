package syntax

// LogicalExpr represents a short-circuiting logical expression (&&, ||, ??).
type LogicalExpr struct {
	Op    TokenKind
	Left  Expr
	Right Expr
	Span  Span
}

func (n *LogicalExpr) GetSpan() Span { return n.Span }

func (n *LogicalExpr) exprNode() {}
