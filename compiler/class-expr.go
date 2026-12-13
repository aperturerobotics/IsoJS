package compiler

type ClassExpr struct {
	Sp      Span
	Name    string
	Super   Expr
	Members []ClassMember
}

func (e *ClassExpr) Span() Span { return e.Sp }

func (e *ClassExpr) exprNode() {}
