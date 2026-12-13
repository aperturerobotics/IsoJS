package syntax

// BlockStmt represents a "{ ... }" block statement.
type BlockStmt struct {
	// Body lists the statements in the block.
	Body []Stmt
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *BlockStmt) GetSpan() Span { return n.Span }

func (n *BlockStmt) stmtNode() {}
