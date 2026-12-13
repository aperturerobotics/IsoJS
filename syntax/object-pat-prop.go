package syntax

// ObjectPatProp is one property entry inside an ObjectPat.
type ObjectPatProp struct {
	Key       Expr
	Value     Pat
	Computed  bool
	Shorthand bool
	Span      Span
}
