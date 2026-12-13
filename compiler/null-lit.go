package compiler

type NullLit struct {
	Sp Span
}

func (e *NullLit) Span() Span { return e.Sp }

func (e *NullLit) exprNode() {}
