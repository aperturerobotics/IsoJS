package compiler

// EmptyStmt is the AST node for an empty statement.
type EmptyStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Erased reports whether this stands for a TypeScript declaration the
	// parser erased, rather than a written ;.
	Erased bool
	// Ambient lists the variable, function and class declarations of an
	// erased ambient declaration, which bind no runtime value; the analyzer
	// reads them only to check redeclarations.
	Ambient []Stmt
	// AmbientScope reports that Ambient forms a namespace or module body's
	// scope rather than declaring in the enclosing one.
	AmbientScope bool
}

// Span returns the source span of the node.
func (s *EmptyStmt) Span() Span { return s.Sp }

func (s *EmptyStmt) stmtNode() {}
