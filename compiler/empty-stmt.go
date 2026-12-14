package compiler

// EmptyStmt is the AST node for an empty statement.
type EmptyStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Erased reports whether this stands for a TypeScript declaration the
	// parser erased, rather than a written ;.
	Erased bool
}

// Span returns the source span of the node.
func (s *EmptyStmt) Span() Span { return s.Sp }

func (s *EmptyStmt) stmtNode() {}
