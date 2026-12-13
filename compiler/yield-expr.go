package compiler

type YieldExpr struct {
	Sp       Span
	Arg      Expr
	Delegate bool
}

func (e *YieldExpr) Span() Span { return e.Sp }

func (e *YieldExpr) exprNode() {}
