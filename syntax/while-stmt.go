package syntax

// WhileStmt represents a while loop.
type WhileStmt struct {
	// Test is the condition that selects the branch or loop iteration.
	Test Expr
	// Body is the loop body.
	Body Stmt
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *WhileStmt) GetSpan() Span { return n.Span }

func (n *WhileStmt) stmtNode() {}
