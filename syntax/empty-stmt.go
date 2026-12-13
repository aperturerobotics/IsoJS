package syntax

// EmptyStmt represents a standalone semicolon.
type EmptyStmt struct {
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *EmptyStmt) GetSpan() Span { return n.Span }

func (n *EmptyStmt) stmtNode() {}
