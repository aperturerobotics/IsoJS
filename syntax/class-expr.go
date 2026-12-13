package syntax

// ClassExpr represents a class expression.
type ClassExpr struct {
	// Class is the class expression's class.
	Class *ClassNode
}

// GetSpan returns the source range covered by the node.
func (n *ClassExpr) GetSpan() Span { return n.Class.Span }

func (n *ClassExpr) exprNode() {}
