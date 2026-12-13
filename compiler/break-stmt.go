package compiler

// BreakStmt is the AST node for a break statement.
type BreakStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Label is the target label, or empty when unlabeled.
	Label string
}

// Span returns the source span of the node.
func (s *BreakStmt) Span() Span { return s.Sp }

func (s *BreakStmt) stmtNode() {}
