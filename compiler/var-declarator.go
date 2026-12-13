package compiler

type VarDeclarator struct {
	Sp   Span
	ID   Pattern
	Init Expr
}
