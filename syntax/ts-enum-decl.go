package syntax

// TSEnumDecl represents a TypeScript enum or const enum declaration.
type TSEnumDecl struct {
	// Const reports whether this is a const enum.
	Const bool
	// Declare reports whether the enum is ambient.
	Declare bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSEnumDecl) GetSpan() Span { return n.Span }

func (n *TSEnumDecl) stmtNode() {}
