package compiler

type BoolLit struct {
	Sp  Span
	Val bool
}

func (e *BoolLit) Span() Span { return e.Sp }

func (e *BoolLit) exprNode() {}
