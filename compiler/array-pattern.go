package compiler

type ArrayPattern struct {
	Sp    Span
	Elems []ArrayPatternElem
}

func (p *ArrayPattern) Span() Span { return p.Sp }

func (p *ArrayPattern) patternNode() {}
