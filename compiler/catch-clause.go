package compiler

// CatchClause is the AST node for a catch clause.
type CatchClause struct {
	// Sp is the source span of the node.
	Sp Span
	// Param is the bound parameter pattern.
	Param Pattern // nil for optional catch binding
	// Body is the code executed.
	Body *BlockStmt
}

// Span returns the source span of the node.
func (c *CatchClause) Span() Span { return c.Sp }
