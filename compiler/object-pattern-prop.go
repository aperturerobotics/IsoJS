package compiler

type ObjectPatternProp struct {
	Sp       Span
	Computed bool
	Key      Expr
	KeyName  string
	Value    Pattern
	Default  Expr
	Rest     bool
}
