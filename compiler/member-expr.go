package compiler

// MemberExpr is the AST node for a member expression.
type MemberExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Object is the expression whose property is accessed.
	Object Expr
	// Property is the accessed property expression.
	Property Expr
	// Computed reports whether the key is a computed expression.
	Computed bool
	// Optional reports whether the access uses optional chaining.
	Optional bool
}

// Span returns the source span of the node.
func (e *MemberExpr) Span() Span { return e.Sp }

func (e *MemberExpr) exprNode() {}
