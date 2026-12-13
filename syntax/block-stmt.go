package syntax

// BlockStmt represents a "{ ... }" block statement.
type BlockStmt struct {
	Body    []Stmt
	ScopeID ScopeID
	Span    Span
}

func (n *BlockStmt) GetSpan() Span { return n.Span }

func (n *BlockStmt) stmtNode() {}
