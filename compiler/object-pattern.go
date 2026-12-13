package compiler

// ObjectPattern is the AST node for an object pattern.
type ObjectPattern struct {
	// Sp is the source span of the node.
	Sp Span
	// Props lists the properties in source order.
	Props []ObjectPatternProp
}

// Span returns the source span of the node.
func (p *ObjectPattern) Span() Span { return p.Sp }

func (p *ObjectPattern) patternNode() {}
