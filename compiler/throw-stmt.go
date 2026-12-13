package compiler

// ThrowStmt is the AST node for a throw statement.
type ThrowStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Arg is the operand expression, or nil when absent.
	Arg Expr
}

// Span returns the source span of the node.
func (s *ThrowStmt) Span() Span { return s.Sp }

func (s *ThrowStmt) stmtNode() {}
