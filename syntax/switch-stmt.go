package syntax

// SwitchStmt represents a switch statement.
type SwitchStmt struct {
	Discriminant Expr
	Cases        []SwitchCase
	ScopeID      ScopeID
	Span         Span
}

func (n *SwitchStmt) GetSpan() Span { return n.Span }

func (n *SwitchStmt) stmtNode() {}
