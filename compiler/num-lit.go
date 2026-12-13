package compiler

type NumLit struct {
	Sp  Span
	Val float64
	Raw string
}

func (e *NumLit) Span() Span { return e.Sp }

func (e *NumLit) exprNode() {}
