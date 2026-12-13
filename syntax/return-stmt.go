package syntax

// ReturnStmt represents a return statement.
type ReturnStmt struct {
	Arg  Expr // nil if bare return
	Span Span
}

func (n *ReturnStmt) GetSpan() Span { return n.Span }

func (n *ReturnStmt) stmtNode() {}
