package compiler

type SpreadExpr struct {
	Sp  Span
	Arg Expr
}

func (e *SpreadExpr) Span() Span { return e.Sp }

func (e *SpreadExpr) exprNode() {}
