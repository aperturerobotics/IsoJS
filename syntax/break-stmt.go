package syntax

// BreakStmt represents a break statement.
type BreakStmt struct {
	// Label is the target label, or empty for an unlabeled break.
	Label string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *BreakStmt) GetSpan() Span { return n.Span }

func (n *BreakStmt) stmtNode() {}
