package syntax

// ObjectProp represents one entry in an ObjectExpr.
type ObjectProp struct {
	// Kind is the property category.
	Kind PropKind
	// Key is the property key, or nil for spread.
	Key Expr
	// Value is the property value expression.
	Value Expr
	// Computed reports whether the key is a bracketed expression.
	Computed bool
	// Shorthand reports whether the property uses shorthand syntax.
	Shorthand bool
	// Span is the source range covered by the node.
	Span Span
}
