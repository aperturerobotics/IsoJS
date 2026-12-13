package syntax

// LabeledStmt represents a labeled statement.
type LabeledStmt struct {
	Label string
	Body  Stmt
	Span  Span
}

func (n *LabeledStmt) GetSpan() Span { return n.Span }

func (n *LabeledStmt) stmtNode() {}
