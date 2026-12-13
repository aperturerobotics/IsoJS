package compiler

type ThisExpr struct {
	Sp Span
}

func (e *ThisExpr) Span() Span { return e.Sp }

func (e *ThisExpr) exprNode() {}
