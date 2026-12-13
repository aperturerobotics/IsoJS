package compiler

type SeqExpr struct {
	Sp    Span
	Exprs []Expr
}

func (e *SeqExpr) Span() Span { return e.Sp }

func (e *SeqExpr) exprNode() {}
