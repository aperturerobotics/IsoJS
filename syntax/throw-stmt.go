package syntax

// ThrowStmt represents a throw statement.
type ThrowStmt struct {
	Arg  Expr
	Span Span
}

func (n *ThrowStmt) GetSpan() Span { return n.Span }

func (n *ThrowStmt) stmtNode() {}
