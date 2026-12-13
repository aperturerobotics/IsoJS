package compiler

// ArrayPattern is the AST node for an array pattern.
type ArrayPattern struct {
	// Sp is the source span of the node.
	Sp Span
	// Elems lists the elements in source order.
	Elems []ArrayPatternElem
}

// Span returns the source span of the node.
func (p *ArrayPattern) Span() Span { return p.Sp }

func (p *ArrayPattern) patternNode() {}
