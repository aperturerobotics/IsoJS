package compiler

// WhileStmt is the AST node for a while statement.
type WhileStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Test is the condition expression.
	Test Expr
	// Body is the code executed.
	Body Stmt
}

// Span returns the source span of the node.
func (s *WhileStmt) Span() Span { return s.Sp }

func (s *WhileStmt) stmtNode() {}
