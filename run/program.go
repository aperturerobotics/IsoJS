package run

// Program is a compiled program: its functions, the globals it names, and its entry function.
type Program struct {
	// Protos are the program's function bodies.
	Protos []*FuncProto
	// Globals are the atoms of the global names the program uses.
	Globals []Atom
	// Entry is the index in Protos of the entry function.
	Entry int
	// Source is the program text the bytecode came from.
	Source string
	// BigInts are the texts of the program's BigInt constants.
	BigInts []string
}

// Clone returns a copy of the program whose tables may be changed independently.
func (p *Program) Clone() *Program {
	// Copy each prototype and its opcode slice so the clone owns its code.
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
