package syntax

// LabeledStmt represents a labeled statement.
type LabeledStmt struct {
	// Label is the label name.
	Label string
	// Body is the labeled statement.
	Body Stmt
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *LabeledStmt) GetSpan() Span { return n.Span }

func (n *LabeledStmt) stmtNode() {}
