package syntax

// IfStmt represents an if/else statement.
type IfStmt struct {
	// Test is the condition that selects the branch or loop iteration.
	Test Expr
	// Consequent is the statement run when the test is truthy.
	Consequent Stmt
	// Alternate is the else statement, or nil.
	Alternate Stmt
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *IfStmt) GetSpan() Span { return n.Span }

func (n *IfStmt) stmtNode() {}
