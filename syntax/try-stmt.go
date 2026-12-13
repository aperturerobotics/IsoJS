package syntax

// TryStmt represents a try/catch/finally statement.
type TryStmt struct {
	// Block is the protected block.
	Block *BlockStmt
	// Handler is the catch clause, or nil.
	Handler *CatchClause
	// Finalizer is the finally block, or nil.
	Finalizer *BlockStmt
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TryStmt) GetSpan() Span { return n.Span }

func (n *TryStmt) stmtNode() {}
