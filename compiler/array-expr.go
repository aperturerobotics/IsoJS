package compiler

type ArrayExpr struct {
	Sp    Span
	Elems []Expr // nil for hole
}

func (e *ArrayExpr) Span() Span { return e.Sp }

func (e *ArrayExpr) exprNode() {}
