package compiler

// IfStmt is the AST node for an if statement.
type IfStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Test is the condition expression.
	Test Expr
	// Cons is the branch taken when the test is true.
	Cons Stmt
	// Alt is the branch taken when the test is false, or nil.
	Alt Stmt
}

// Span returns the source span of the node.
func (s *IfStmt) Span() Span { return s.Sp }

func (s *IfStmt) stmtNode() {}
