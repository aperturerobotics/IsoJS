package compiler

type BinaryExpr struct {
	Sp    Span
	Op    string
	Left  Expr
	Right Expr
}

func (e *BinaryExpr) Span() Span { return e.Sp }

func (e *BinaryExpr) exprNode() {}
