package compiler

type AssignExpr struct {
	Sp    Span
	Op    string // "=", "+=", "-=", etc.
	Left  Expr
	Right Expr
}

func (e *AssignExpr) Span() Span { return e.Sp }

func (e *AssignExpr) exprNode() {}
