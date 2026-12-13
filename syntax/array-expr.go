package syntax

// ArrayExpr represents an array literal (nil element represents an elision/hole).
type ArrayExpr struct {
	Elems []Expr
	Span  Span
}

func (n *ArrayExpr) GetSpan() Span { return n.Span }

func (n *ArrayExpr) exprNode() {}
