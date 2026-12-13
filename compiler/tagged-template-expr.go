package compiler

// TaggedTemplateExpr is the AST node for a tagged template expression.
type TaggedTemplateExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Tag is the function expression applied to the template.
	Tag Expr
	// Quasi is the template literal passed to the tag.
	Quasi *TemplateExpr
}

// Span returns the source span of the node.
func (e *TaggedTemplateExpr) Span() Span { return e.Sp }

func (e *TaggedTemplateExpr) exprNode() {}
