package compiler

type LogicalExpr struct {
	Sp    Span
	Op    string // "&&", "||", "??"
	Left  Expr
	Right Expr
}

func (e *LogicalExpr) Span() Span { return e.Sp }

func (e *LogicalExpr) exprNode() {}
