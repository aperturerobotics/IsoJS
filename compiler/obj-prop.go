package compiler

type ObjProp struct {
	Sp        Span
	Kind      ObjPropKind
	Computed  bool
	Shorthand bool
	Key       Expr
	KeyName   string
	Value     Expr
}
