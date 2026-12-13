package compiler

type CatchClause struct {
	Sp    Span
	Param Pattern // nil for optional catch binding
	Body  *BlockStmt
}

func (c *CatchClause) Span() Span { return c.Sp }
