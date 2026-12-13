package syntax

// DoWhileStmt represents a do-while loop.
type DoWhileStmt struct {
	// Body is the loop body.
	Body Stmt
	// Test is the condition that selects the branch or loop iteration.
	Test Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *DoWhileStmt) GetSpan() Span { return n.Span }

func (n *DoWhileStmt) stmtNode() {}
