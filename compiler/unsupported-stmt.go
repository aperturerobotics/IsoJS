package compiler

// UnsupportedStmt is a statement psychoscript parses but refuses when it
// runs, such as an export nested below the program body. Kind is its
// ESTree kind, which the failure names.
type UnsupportedStmt struct {
	// Sp is the source span of the node.
	Sp Span
	// Kind is the statement's ESTree kind.
	Kind string
}

// Span returns the source span of the node.
func (s *UnsupportedStmt) Span() Span { return s.Sp }

func (s *UnsupportedStmt) stmtNode() {}
