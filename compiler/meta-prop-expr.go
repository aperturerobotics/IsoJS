package compiler

// MetaPropExpr is the AST node for a meta prop expression.
type MetaPropExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Meta is the meta keyword that qualifies the property.
	Meta string // "new"
	// Prop is the meta property name.
	Prop string // "target"
}

// Span returns the source span of the node.
func (e *MetaPropExpr) Span() Span { return e.Sp }

func (e *MetaPropExpr) exprNode() {}
