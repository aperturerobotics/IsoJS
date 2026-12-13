package syntax

// SwitchCase is one case or default branch in a SwitchStmt.
type SwitchCase struct {
	// Test is the case expression, or nil for default.
	Test Expr
	// Consequent lists the statements run for the case.
	Consequent []Stmt
	// Span is the source range covered by the node.
	Span Span
}
