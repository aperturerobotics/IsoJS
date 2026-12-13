package syntax

// TemplateLit represents a template literal.
type TemplateLit struct {
	// Quasis lists the string parts surrounding the substitutions.
	Quasis []TemplateElem
	// Exprs lists the substitution expressions.
	Exprs []Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TemplateLit) GetSpan() Span { return n.Span }

func (n *TemplateLit) exprNode() {}
