package compiler

// IdentPattern is the AST node for an ident pattern.
type IdentPattern struct {
	// Sp is the source span of the node.
	Sp Span
	// Name is the identifier name.
	Name string
}

// Span returns the source span of the node.
func (p *IdentPattern) Span() Span { return p.Sp }

func (p *IdentPattern) patternNode() {}
