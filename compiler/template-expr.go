package compiler

type TemplateExpr struct {
	Sp          Span
	Quasis      []string
	QuasisValid []bool
	RawQuasis   []string
	Exprs       []Expr
}

func (e *TemplateExpr) Span() Span { return e.Sp }

func (e *TemplateExpr) exprNode() {}
