package syntax

// TryStmt represents a try/catch/finally statement.
type TryStmt struct {
	Block     *BlockStmt
	Handler   *CatchClause
	Finalizer *BlockStmt
	Span      Span
}

func (n *TryStmt) GetSpan() Span { return n.Span }

func (n *TryStmt) stmtNode() {}
