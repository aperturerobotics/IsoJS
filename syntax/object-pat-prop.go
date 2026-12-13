package syntax

// ObjectPatProp is one property entry inside an ObjectPat.
type ObjectPatProp struct {
	// Key is the property key expression.
	Key Expr
	// Value is the pattern bound to the key.
	Value Pat
	// Computed reports whether the key is a bracketed expression.
	Computed bool
	// Shorthand reports whether the property uses shorthand syntax.
	Shorthand bool
	// Span is the source range covered by the node.
	Span Span
}
