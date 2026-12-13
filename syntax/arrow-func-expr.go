package syntax

// ArrowFuncExpr represents an arrow function expression.
type ArrowFuncExpr struct {
	// Params lists the formal parameters in order.
	Params []Param
	// BodyBlock is the block body, or nil for an expression body. Mutually exclusive with BodyExpr.
	BodyBlock *BlockStmt
	// BodyExpr is the expression body, or nil for a block body.
	BodyExpr Expr
	// Async reports whether the arrow function is async.
	Async bool
	// Expression reports whether the arrow function has an expression body.
	Expression bool
	// ScopeID is the scope of the arrow function.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ArrowFuncExpr) GetSpan() Span { return n.Span }

func (n *ArrowFuncExpr) exprNode() {}
