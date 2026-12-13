package compiler

type AwaitExpr struct {
	Sp  Span
	Arg Expr
}

func (e *AwaitExpr) Span() Span { return e.Sp }

func (e *AwaitExpr) exprNode() {}
