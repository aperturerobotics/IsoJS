package compiler

// BlockStmt is the AST node for a block statement.
type BlockStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Body is the code executed.
	Body []Stmt
}

// Span returns the source span of the node.
func (s *BlockStmt) Span() Span { return s.Sp }

func (s *BlockStmt) stmtNode() {}
