package syntax

// SwitchStmt represents a switch statement.
type SwitchStmt struct {
	// Discriminant is the switch expression compared against each case.
	Discriminant Expr
	// Cases lists the case clauses in source order.
	Cases []SwitchCase
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *SwitchStmt) GetSpan() Span { return n.Span }

func (n *SwitchStmt) stmtNode() {}
