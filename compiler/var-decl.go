package compiler

// VarDecl is the AST node for a var declaration.
type VarDecl struct {
	// Sp is the source span of the node.
	Sp Span
	// Kind classifies the node as one of the VarKind values.
	Kind VarKind
	// Declare reports whether this is a TypeScript ambient declaration.
	Declare bool
	// Decls lists the declarators in source order.
	Decls []VarDeclarator
	// Using marks a using or await using declaration. psychoscript parses
	// these but disposes nothing, so one binds as a const.
	Using bool

	// hoisted reports that hoistLexical declared this statement at block entry.
	hoisted bool
}

// Span returns the source span of the node.
func (s *VarDecl) Span() Span { return s.Sp }

func (s *VarDecl) stmtNode() {}
