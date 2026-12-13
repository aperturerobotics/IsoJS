package compiler

type ObjectPattern struct {
	Sp    Span
	Props []ObjectPatternProp
}

func (p *ObjectPattern) Span() Span { return p.Sp }

func (p *ObjectPattern) patternNode() {}
