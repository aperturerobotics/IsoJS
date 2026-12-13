package compiler

// SeqExpr is the AST node for a seq expression.
type SeqExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Exprs lists the comma separated expressions in order.
	Exprs []Expr
}

// Span returns the source span of the node.
func (e *SeqExpr) Span() Span { return e.Sp }

func (e *SeqExpr) exprNode() {}
