package compiler

// ForStmt is the AST node for a for statement.
type ForStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// InitDecl is the declaration in the init clause, or nil.
	InitDecl *VarDecl
	// InitExpr is the expression in the init clause, or nil.
	InitExpr Expr
	// Test is the condition expression.
	Test Expr
	// Update is the update expression, or nil.
	Update Expr
	// Body is the code executed.
	Body Stmt
}

// Span returns the source span of the node.
func (s *ForStmt) Span() Span { return s.Sp }

func (s *ForStmt) stmtNode() {}
