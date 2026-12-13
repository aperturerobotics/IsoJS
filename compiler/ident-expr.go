package compiler

type IdentExpr struct {
	Sp   Span
	Name string
}

func (e *IdentExpr) Span() Span { return e.Sp }

func (e *IdentExpr) exprNode() {}
