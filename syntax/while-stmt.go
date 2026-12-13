package syntax

// WhileStmt represents a while loop.
type WhileStmt struct {
	Test Expr
	Body Stmt
	Span Span
}

func (n *WhileStmt) GetSpan() Span { return n.Span }

func (n *WhileStmt) stmtNode() {}
