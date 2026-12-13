package syntax

// BreakStmt represents a break statement.
type BreakStmt struct {
	Label string
	Span  Span
}

func (n *BreakStmt) GetSpan() Span { return n.Span }

func (n *BreakStmt) stmtNode() {}
