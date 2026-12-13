package compiler

type MetaPropExpr struct {
	Sp   Span
	Meta string // "new"
	Prop string // "target"
}

func (e *MetaPropExpr) Span() Span { return e.Sp }

func (e *MetaPropExpr) exprNode() {}
