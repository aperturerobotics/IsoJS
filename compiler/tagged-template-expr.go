package compiler

type TaggedTemplateExpr struct {
	Sp    Span
	Tag   Expr
	Quasi *TemplateExpr
}

func (e *TaggedTemplateExpr) Span() Span { return e.Sp }

func (e *TaggedTemplateExpr) exprNode() {}
