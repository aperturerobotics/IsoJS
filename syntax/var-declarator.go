package syntax

// VarDeclarator is one "id = init" entry in a VarDecl.
type VarDeclarator struct {
	// ID is the bound pattern.
	ID Pat
	// Init is the initializer expression.
	Init Expr
	// Span is the source range covered by the node.
	Span Span
}
