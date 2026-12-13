package compiler

// NewExpr is the AST node for a new expression.
type NewExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Callee is the expression being called or constructed.
	Callee Expr
	// Args lists the argument expressions in order.
	Args []Expr
}

// Span returns the source span of the node.
func (e *NewExpr) Span() Span { return e.Sp }

func (e *NewExpr) exprNode() {}
