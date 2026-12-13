package compiler

// ExprStmt is the AST node for an expr statement.
type ExprStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Expr is the wrapped expression.
	Expr Expr
}

// Span returns the source span of the node.
func (s *ExprStmt) Span() Span { return s.Sp }

func (s *ExprStmt) stmtNode() {}
