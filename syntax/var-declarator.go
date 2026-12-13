package syntax

// VarDeclarator is one "id = init" entry in a VarDecl.
type VarDeclarator struct {
	ID   Pat
	Init Expr // nil if uninitialized
	Span Span
}
