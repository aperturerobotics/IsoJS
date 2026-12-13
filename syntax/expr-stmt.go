package syntax

// ExprStmt represents an expression evaluated as a statement.
type ExprStmt struct {
	Expr Expr
	Span Span
}

func (n *ExprStmt) GetSpan() Span { return n.Span }

func (n *ExprStmt) stmtNode() {}
