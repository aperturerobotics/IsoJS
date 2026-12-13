package compiler

type CondExpr struct {
	Sp   Span
	Test Expr
	Cons Expr
	Alt  Expr
}

func (e *CondExpr) Span() Span { return e.Sp }

func (e *CondExpr) exprNode() {}
