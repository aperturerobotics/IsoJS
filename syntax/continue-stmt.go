package syntax

// ContinueStmt represents a continue statement.
type ContinueStmt struct {
	Label string
	Span  Span
}

func (n *ContinueStmt) GetSpan() Span { return n.Span }

func (n *ContinueStmt) stmtNode() {}
