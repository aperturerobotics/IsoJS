package compiler

// FuncParam is the AST node for a func param.
type FuncParam struct {
	// Sp is the source span of the node.
	Sp Span
	// Pattern is the binding or assignment target.
	Pattern Pattern
	// Default is the initializer used when the value is undefined, or nil if none.
	Default Expr
	// Rest reports whether this is a rest element.
	Rest bool
}
