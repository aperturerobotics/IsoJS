package syntax

// TemplateLit represents a template literal.
type TemplateLit struct {
	Quasis []TemplateElem
	Exprs  []Expr
	Span   Span
}

func (n *TemplateLit) GetSpan() Span { return n.Span }

func (n *TemplateLit) exprNode() {}
