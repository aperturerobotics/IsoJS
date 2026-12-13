package compiler

type UpdateExpr struct {
	Sp     Span
	Op     string // "++" or "--"
	Prefix bool
	Arg    Expr
}

func (e *UpdateExpr) Span() Span { return e.Sp }

func (e *UpdateExpr) exprNode() {}
