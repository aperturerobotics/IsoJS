package compiler

// ObjectExpr is the AST node for an object expression.
type ObjectExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Props lists the properties in source order.
	Props []ObjProp
	// SpreadComma reports that a comma follows a spread property, which an
	// assignment target may not have.
	SpreadComma bool
}

// Span returns the source span of the node.
func (e *ObjectExpr) Span() Span { return e.Sp }

func (e *ObjectExpr) exprNode() {}
