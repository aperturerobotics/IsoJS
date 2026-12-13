package compiler

// CondExpr is the AST node for a cond expression.
type CondExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Test is the condition expression.
	Test Expr
	// Cons is the branch taken when the test is true.
	Cons Expr
	// Alt is the branch taken when the test is false, or nil.
	Alt Expr
}

// Span returns the source span of the node.
func (e *CondExpr) Span() Span { return e.Sp }

func (e *CondExpr) exprNode() {}
