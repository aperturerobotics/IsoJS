package compiler

type UnaryExpr struct {
	Sp  Span
	Op  string
	Arg Expr
}

func (e *UnaryExpr) Span() Span { return e.Sp }

func (e *UnaryExpr) exprNode() {}
