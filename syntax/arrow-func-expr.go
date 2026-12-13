package syntax

// ArrowFuncExpr represents an arrow function expression.
type ArrowFuncExpr struct {
	Params     []Param
	BodyBlock  *BlockStmt // mutually exclusive with BodyExpr
	BodyExpr   Expr
	Async      bool
	Expression bool
	ScopeID    ScopeID
	Span       Span
}

func (n *ArrowFuncExpr) GetSpan() Span { return n.Span }

func (n *ArrowFuncExpr) exprNode() {}
