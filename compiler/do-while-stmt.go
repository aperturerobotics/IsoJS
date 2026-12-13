package compiler

// DoWhileStmt is the AST node for a do while statement.
type DoWhileStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Body is the code executed.
	Body Stmt
	// Test is the condition expression.
	Test Expr
}

// Span returns the source span of the node.
func (s *DoWhileStmt) Span() Span { return s.Sp }

func (s *DoWhileStmt) stmtNode() {}
