package syntax

// SwitchCase is one case or default branch in a SwitchStmt.
type SwitchCase struct {
	Test       Expr // nil for default
	Consequent []Stmt
	Span       Span
}
