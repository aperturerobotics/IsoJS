package compiler

// IdentExpr is the AST node for an ident expression.
type IdentExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string

	// sym is one plus the resolved symbol ID, or zero when unresolved.
	sym uint32
}

// Span returns the source span of the node.
func (e *IdentExpr) Span() Span { return e.Sp }

func (e *IdentExpr) exprNode() {}
