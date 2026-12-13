package compiler

// SwitchCase is the AST node for a switch case.
type SwitchCase struct {
	// Sp is the source span of the node.
	Sp Span
	// Test is the case expression, or nil for the default clause.
	Test Expr // nil for default
	// Cons lists the statements run when the case is selected.
	Cons []Stmt
}
