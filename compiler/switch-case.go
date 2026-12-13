package compiler

type SwitchCase struct {
	Sp   Span
	Test Expr // nil for default
	Cons []Stmt
}
