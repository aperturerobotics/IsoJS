package compiler

// IdentPattern is the AST node for an ident pattern.
type IdentPattern struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string

	// sym is one plus the declared symbol ID, or zero when unset.
	sym uint32
}

// Span returns the source span of the node.
func (p *IdentPattern) Span() Span { return p.Sp }

func (p *IdentPattern) patternNode() {}
