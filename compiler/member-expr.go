package compiler

type MemberExpr struct {
	Sp       Span
	Object   Expr
	Property Expr
	Computed bool
	Optional bool
}

func (e *MemberExpr) Span() Span { return e.Sp }

func (e *MemberExpr) exprNode() {}
