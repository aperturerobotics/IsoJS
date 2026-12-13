package syntax

// FuncExpr represents a function expression.
type FuncExpr struct {
	Func *FuncNode
}

func (n *FuncExpr) GetSpan() Span { return n.Func.Span }

func (n *FuncExpr) exprNode() {}
