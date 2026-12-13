package compiler

type FuncParam struct {
	Sp      Span
	Pattern Pattern
	Default Expr
	Rest    bool
}
