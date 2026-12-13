package compiler

type ParenExpr struct {
	Sp   Span
	Expr Expr
}

func (e *ParenExpr) Span() Span { return e.Sp }

func (e *ParenExpr) exprNode() {}
