package syntax

// TSEnumDecl represents a TypeScript enum or const enum declaration.
type TSEnumDecl struct {
	Const   bool
	Declare bool
	Span    Span
}

func (n *TSEnumDecl) GetSpan() Span { return n.Span }

func (n *TSEnumDecl) stmtNode() {}
