package compiler

// TemplateExpr is the AST node for a template expression.
type TemplateExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Quasis holds the cooked text of each string part, one more than Exprs.
	Quasis []string
	// QuasisValid reports per part whether the cooked text is valid; invalid escapes are allowed only in tagged templates.
	QuasisValid []bool
	// RawQuasis holds the raw source text of each string part.
	RawQuasis []string
	// Exprs lists the substituted expressions between the string parts.
	Exprs []Expr
	// badEsc is the offset of the first invalid escape's backslash, which
	// an untagged template reports; zero when every part is valid.
	badEsc uint32
}

// Span returns the source span of the node.
func (e *TemplateExpr) Span() Span { return e.Sp }

func (e *TemplateExpr) exprNode() {}
