package compiler

// ArrayExpr is the AST node for an array expression.
type ArrayExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Elems lists the elements in source order.
	Elems []Expr // nil for hole
	// SpreadComma reports that a comma follows a spread element, which an
	// assignment target may not have.
	SpreadComma bool
}

// Span returns the source span of the node.
func (e *ArrayExpr) Span() Span { return e.Sp }

func (e *ArrayExpr) exprNode() {}
