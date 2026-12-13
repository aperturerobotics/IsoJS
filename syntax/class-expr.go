package syntax

// ClassExpr represents a class expression.
type ClassExpr struct {
	Class *ClassNode
}

func (n *ClassExpr) GetSpan() Span { return n.Class.Span }

func (n *ClassExpr) exprNode() {}
