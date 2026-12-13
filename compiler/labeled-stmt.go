package compiler

// LabeledStmt is the AST node for a labeled statement.
type LabeledStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Label is the target label, or empty when unlabeled.
	Label string
	// Body is the code executed.
	Body Stmt
}

// Span returns the source span of the node.
func (s *LabeledStmt) Span() Span { return s.Sp }

func (s *LabeledStmt) stmtNode() {}
