package compiler

type FuncExpr struct {
	Sp        Span
	Name      string
	Params    []FuncParam
	Body      *BlockStmt
	Async     bool
	Generator bool
}

func (e *FuncExpr) Span() Span { return e.Sp }

func (e *FuncExpr) exprNode() {}
