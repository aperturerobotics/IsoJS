package compiler

type SuperExpr struct {
	Sp Span
}

func (e *SuperExpr) Span() Span { return e.Sp }

func (e *SuperExpr) exprNode() {}
