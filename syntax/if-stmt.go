package syntax

// IfStmt represents an if/else statement.
type IfStmt struct {
	Test       Expr
	Consequent Stmt
	Alternate  Stmt // nil if no else
	Span       Span
}

func (n *IfStmt) GetSpan() Span { return n.Span }

func (n *IfStmt) stmtNode() {}
