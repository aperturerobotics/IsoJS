package compiler

// SwitchStmt is the AST node for a switch statement.
type SwitchStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Disc is the discriminant expression compared against each case.
	Disc Expr
	// Cases lists the case clauses in source order.
	Cases []SwitchCase
}

// Span returns the source span of the node.
func (s *SwitchStmt) Span() Span { return s.Sp }

func (s *SwitchStmt) stmtNode() {}
