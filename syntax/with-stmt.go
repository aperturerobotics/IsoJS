package syntax

// WithStmt represents a with statement.
type WithStmt struct {
	Object Expr
	Body   Stmt
	Span   Span
}

func (n *WithStmt) GetSpan() Span { return n.Span }

func (n *WithStmt) stmtNode() {}
