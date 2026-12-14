package compiler

// ArrayExpr is the AST node for an array expression.
type ArrayExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Elems lists the elements in source order.
	Elems []Expr // nil for hole
	// SpreadComma is the first spread element a comma follows, which an
	// assignment target may not have; nil when there is none.
	SpreadComma *SpreadComma
}

// Span returns the source span of the node.
func (e *ArrayExpr) Span() Span { return e.Sp }

func (e *ArrayExpr) exprNode() {}
