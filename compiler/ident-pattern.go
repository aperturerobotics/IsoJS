package compiler

type IdentPattern struct {
	Sp   Span
	Name string
}

func (p *IdentPattern) Span() Span { return p.Sp }

func (p *IdentPattern) patternNode() {}
