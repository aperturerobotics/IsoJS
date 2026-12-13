package compiler

// IdentExpr is the AST node for an ident expression.
type IdentExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string
}

// Span returns the source span of the node.
func (e *IdentExpr) Span() Span { return e.Sp }

func (e *IdentExpr) exprNode() {}
