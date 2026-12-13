package compiler

type StrLit struct {
	Sp  Span
	Val string
}

func (e *StrLit) Span() Span { return e.Sp }

func (e *StrLit) exprNode() {}
