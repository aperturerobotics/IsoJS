package compiler

// CallExpr is the AST node for a call expression.
type CallExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Callee is the expression being called or constructed.
	Callee Expr
	// Args lists the argument expressions in order.
	Args []Expr
	// Optional reports whether the access uses optional chaining.
	Optional bool
}

// Span returns the source span of the node.
func (e *CallExpr) Span() Span { return e.Sp }

func (e *CallExpr) exprNode() {}
