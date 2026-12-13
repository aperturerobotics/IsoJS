package syntax

// ContinueStmt represents a continue statement.
type ContinueStmt struct {
	// Label is the target label, or empty for an unlabeled continue.
	Label string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ContinueStmt) GetSpan() Span { return n.Span }

func (n *ContinueStmt) stmtNode() {}
