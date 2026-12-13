package syntax

// ImportDecl represents an ES/TS import statement.
type ImportDecl struct {
	// TypeOnly reports whether this is import type.
	TypeOnly bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ImportDecl) GetSpan() Span { return n.Span }

func (n *ImportDecl) stmtNode() {}
