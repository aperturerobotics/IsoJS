package syntax

// FuncExpr represents a function expression.
type FuncExpr struct {
	// Func is the function expression's function.
	Func *FuncNode
}

// GetSpan returns the source range covered by the node.
func (n *FuncExpr) GetSpan() Span { return n.Func.Span }

func (n *FuncExpr) exprNode() {}
