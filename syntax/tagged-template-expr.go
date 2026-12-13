package syntax

// TaggedTemplateExpr represents a tagged template literal.
type TaggedTemplateExpr struct {
	Tag   Expr
	Quasi *TemplateLit
	Span  Span
}

func (n *TaggedTemplateExpr) GetSpan() Span { return n.Span }

func (n *TaggedTemplateExpr) exprNode() {}
