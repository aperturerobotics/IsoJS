package syntax

// TaggedTemplateExpr represents a tagged template literal.
type TaggedTemplateExpr struct {
	// Tag is the tag expression.
	Tag Expr
	// Quasi is the template literal passed to the tag.
	Quasi *TemplateLit
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TaggedTemplateExpr) GetSpan() Span { return n.Span }

func (n *TaggedTemplateExpr) exprNode() {}
