package compiler

type ChainExpr struct {
	Sp   Span
	Expr Expr
}

func (e *ChainExpr) Span() Span { return e.Sp }

func (e *ChainExpr) exprNode() {}
