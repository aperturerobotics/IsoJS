package compiler

// ReturnStmt is the AST node for a return statement.
type ReturnStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Arg is the operand expression, or nil when absent.
	Arg Expr
}

// Span returns the source span of the node.
func (s *ReturnStmt) Span() Span { return s.Sp }

func (s *ReturnStmt) stmtNode() {}
