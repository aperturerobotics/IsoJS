package run

// Program is a compiled program: its functions, the globals it names, and its entry function.
type Program struct {
	Protos  []*FuncProto
	Globals []Atom
	Entry   int
	Source  string
	BigInts []string
}

// Clone returns a copy of the program whose tables may be changed independently.
func (p *Program) Clone() *Program {
	c := *p
	c.Protos = make([]*FuncProto, len(p.Protos))
	for i, pr := range p.Protos {
		cp := *pr
		cp.Code = append([]Op(nil), pr.Code...)
		c.Protos[i] = &cp
	}
	c.Globals = append([]Atom(nil), p.Globals...)
	c.BigInts = append([]string(nil), p.BigInts...)
	return &c
}
