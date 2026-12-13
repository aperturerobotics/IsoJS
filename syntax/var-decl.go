package syntax

// VarDecl represents a var, let, or const declaration.
type VarDecl struct {
	Kind    VarKind
	Decls   []VarDeclarator
	Declare bool // TypeScript ambient declare
	Span    Span
}

func (n *VarDecl) GetSpan() Span { return n.Span }

func (n *VarDecl) stmtNode() {}
