package compiler

// ObjectPatternProp is the AST node for an object pattern prop.
type ObjectPatternProp struct {
	// Sp is the source span of the node.
	Sp Span
	// Computed reports whether the key is a computed expression.
	Computed bool
	// Key is the key expression.
	Key Expr
	// KeyName is the static key name when the key is not computed.
	KeyName string
	// Value is the value expression.
	Value Pattern
	// Default is the initializer used when the value is undefined, or nil if none.
	Default Expr
	// Rest reports whether this is a rest element.
	Rest bool
}
