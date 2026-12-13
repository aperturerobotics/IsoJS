package compiler

// SuperExpr is the AST node for a super expression.
type SuperExpr struct {
	// Sp is the source span of the node.
	Sp Span
}

// Span returns the source span of the node.
func (e *SuperExpr) Span() Span { return e.Sp }

func (e *SuperExpr) exprNode() {}
