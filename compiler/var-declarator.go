package compiler

// VarDeclarator is the AST node for a var declarator.
type VarDeclarator struct {
	// Sp is the source span of the node.
	Sp Span
	// ID is the binding pattern being declared.
	ID Pattern
	// Init is the initializer expression, or nil.
	Init Expr
}
