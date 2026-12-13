package syntax

// EmptyStmt represents a standalone semicolon.
type EmptyStmt struct {
	Span Span
}

func (n *EmptyStmt) GetSpan() Span { return n.Span }

func (n *EmptyStmt) stmtNode() {}
