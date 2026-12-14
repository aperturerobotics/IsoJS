package compiler

// WithStmt is the AST node for a sloppy mode with statement. It parses so its
// early errors are found, and compiles to an unsupported syntax throw, as in
// psychoscript.
type WithStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Object is the scope object expression.
	Object Expr
	// Body is the statement the object would scope.
	Body Stmt
}

// Span returns the source span of the node.
func (s *WithStmt) Span() Span { return s.Sp }

func (s *WithStmt) stmtNode() {}
