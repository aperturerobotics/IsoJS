package compiler

// ObjectExpr is the AST node for an object expression.
type ObjectExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Props lists the properties in source order.
	Props []ObjProp
	// SpreadComma is the first spread property a comma follows, which an
	// assignment target may not have; nil when there is none.
	SpreadComma *SpreadComma
}

// Span returns the source span of the node.
func (e *ObjectExpr) Span() Span { return e.Sp }

func (e *ObjectExpr) exprNode() {}
