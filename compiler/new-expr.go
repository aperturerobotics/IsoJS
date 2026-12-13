package compiler

type NewExpr struct {
	Sp     Span
	Callee Expr
	Args   []Expr
}

func (e *NewExpr) Span() Span { return e.Sp }

func (e *NewExpr) exprNode() {}
