package syntax

// DoWhileStmt represents a do-while loop.
type DoWhileStmt struct {
	Body Stmt
	Test Expr
	Span Span
}

func (n *DoWhileStmt) GetSpan() Span { return n.Span }

func (n *DoWhileStmt) stmtNode() {}
