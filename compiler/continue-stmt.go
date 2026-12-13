package compiler

// ContinueStmt is the AST node for a continue statement.
type ContinueStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Label is the target label, or empty when unlabeled.
	Label string
}

// Span returns the source span of the node.
func (s *ContinueStmt) Span() Span { return s.Sp }

func (s *ContinueStmt) stmtNode() {}
