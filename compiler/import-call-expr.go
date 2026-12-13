package compiler

// ImportCallExpr is the AST node for a dynamic import(specifier, options)
// expression.
type ImportCallExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Source is the specifier expression.
	Source Expr
	// Options is the options expression, evaluated and ignored, or nil.
	Options Expr
}

// Span returns the source span of the node.
func (e *ImportCallExpr) Span() Span { return e.Sp }

func (e *ImportCallExpr) exprNode() {}
