package compiler

// ObjProp is the AST node for an object property.
type ObjProp struct {
	// Sp is the source span of the node.
	Sp Span
	// Kind classifies the node as one of the ObjPropKind values.
	Kind ObjPropKind
	// Computed reports whether the key is a computed expression.
	Computed bool
	// Shorthand reports whether the property uses shorthand syntax.
	Shorthand bool
	// Key is the key expression.
	Key Expr
	// KeyName is the static key name when the key is not computed.
	KeyName string
	// Value is the value expression.
	Value Expr
}
