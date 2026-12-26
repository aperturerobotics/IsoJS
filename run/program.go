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
	// Copy all prototypes and opcodes into contiguous slabs with capped sub-slices
	// so each clone owns its code without per-prototype heap allocations.
	c := *p
	if len(p.Protos) > 0 {
		totalOps := 0
		for _, pr := range p.Protos {
			totalOps += len(pr.Code)
		}
		protos := make([]FuncProto, len(p.Protos))
		var ops []Op
		if totalOps > 0 {
			ops = make([]Op, totalOps)
		}
		c.Protos = make([]*FuncProto, len(p.Protos))
		off := 0
		for i, pr := range p.Protos {
			protos[i] = *pr
			if n := len(pr.Code); n > 0 {
				copy(ops[off:off+n], pr.Code)
				protos[i].Code = ops[off : off+n : off+n]
				off += n
			} else {
				protos[i].Code = nil
			}
			c.Protos[i] = &protos[i]
		}
	} else {
		c.Protos = make([]*FuncProto, 0)
	}
	c.Globals = append([]Atom(nil), p.Globals...)
	c.BigInts = append([]string(nil), p.BigInts...)
	return &c
}
