package compiler

type CallExpr struct {
	Sp       Span
	Callee   Expr
	Args     []Expr
	Optional bool
}

func (e *CallExpr) Span() Span { return e.Sp }

func (e *CallExpr) exprNode() {}
