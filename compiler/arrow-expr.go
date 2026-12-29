package compiler

// ArrowExpr is the AST node for an arrow expression.
type ArrowExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Params lists the formal parameters in order.
	Params []FuncParam
	// BodyStmt is the block body, or nil for an expression body.
	BodyStmt *BlockStmt
	// BodyExpr is the expression body, or nil for a block body.
	BodyExpr Expr
	// Async reports whether the function is async.
	Async bool

	// scopeID is one plus the function scope ID, or zero when unset.
	scopeID int32
}

// Span returns the source span of the node.
func (e *ArrowExpr) Span() Span { return e.Sp }

func (e *ArrowExpr) exprNode() {}
