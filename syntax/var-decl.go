package syntax

// VarDecl represents a var, let, or const declaration.
type VarDecl struct {
	// Kind is var, let or const.
	Kind VarKind
	// Decls lists the declarators in source order.
	Decls []VarDeclarator
	// Declare reports whether this is a TypeScript ambient declaration.
	Declare bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *VarDecl) GetSpan() Span { return n.Span }

func (n *VarDecl) stmtNode() {}
