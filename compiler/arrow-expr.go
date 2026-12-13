package compiler

type ArrowExpr struct {
	Sp       Span
	Params   []FuncParam
	BodyStmt *BlockStmt
	BodyExpr Expr
	Async    bool
}

func (e *ArrowExpr) Span() Span { return e.Sp }

func (e *ArrowExpr) exprNode() {}
