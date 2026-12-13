package compiler

type RegExpLit struct {
	Sp      Span
	Pattern string
	Flags   string
}

func (e *RegExpLit) Span() Span { return e.Sp }

func (e *RegExpLit) exprNode() {}
