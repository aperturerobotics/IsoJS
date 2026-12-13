package syntax

// ExportDecl represents an ES/TS export statement.
type ExportDecl struct {
	// TypeOnly reports whether this is export type.
	TypeOnly bool
	// Decl is the wrapped declaration, or nil.
	Decl Stmt
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ExportDecl) GetSpan() Span { return n.Span }

func (n *ExportDecl) stmtNode() {}
