package compiler

// ForInOfStmt is the AST node for a for in of statement.
type ForInOfStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// IsOf reports a for-of loop rather than for-in.
	IsOf bool
	// IsAwait reports a for-await-of loop.
	IsAwait bool
	// LeftDecl is the declaration bound by the loop head, or nil.
	LeftDecl *VarDecl
	// LeftExpr is the assignment target when the head has no declaration.
	LeftExpr Expr
	// Right is the right operand.
	Right Expr
	// Body is the code executed.
	Body Stmt
}

// Span returns the source span of the node.
func (s *ForInOfStmt) Span() Span { return s.Sp }

func (s *ForInOfStmt) stmtNode() {}
