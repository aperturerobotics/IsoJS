package syntax

// ObjectProp represents one entry in an ObjectExpr.
type ObjectProp struct {
	Kind      PropKind
	Key       Expr // nil for PropSpread
	Value     Expr
	Computed  bool
	Shorthand bool
	Span      Span
}
