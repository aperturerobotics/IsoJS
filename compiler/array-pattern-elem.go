package compiler

// ArrayPatternElem is the AST node for an array pattern elem.
type ArrayPatternElem struct {
	// Sp is the source span of the node.
	Sp Span
	// Pattern is the binding or assignment target.
	Pattern Pattern // nil for hole
	// Default is the initializer used when the value is undefined, or nil if none.
	Default Expr
	// Rest reports whether this is a rest element.
	Rest bool
}
