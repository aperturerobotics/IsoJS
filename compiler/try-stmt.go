package compiler

// TryStmt is the AST node for a try statement.
type TryStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Block is the guarded block.
	Block *BlockStmt
	// Handler is the catch clause, or nil.
	Handler *CatchClause
	// Final is the finally block, or nil.
	Final *BlockStmt
}

// Span returns the source span of the node.
func (s *TryStmt) Span() Span { return s.Sp }

func (s *TryStmt) stmtNode() {}
