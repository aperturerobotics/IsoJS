package compiler

type ObjectExpr struct {
	Sp    Span
	Props []ObjProp
}

func (e *ObjectExpr) Span() Span { return e.Sp }

func (e *ObjectExpr) exprNode() {}
