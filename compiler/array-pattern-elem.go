package compiler

type ArrayPatternElem struct {
	Sp      Span
	Pattern Pattern // nil for hole
	Default Expr
	Rest    bool
}
