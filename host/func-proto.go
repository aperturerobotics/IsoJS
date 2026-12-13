package host

import (
	"sort"
)

// FuncProto is a compiled function: its code, metadata and shape.
type FuncProto struct {
	// IC is the function's inline cache, sized by Meta.ICLen.
	IC IC
	// Code is the instruction sequence.
	Code []Op
	// Meta is the cold metadata shared by every VM that loads the function.
	Meta *ProtoMeta
	// Name is the function name atom.
	Name Atom
	// NParams is the number of declared parameters; Length is the function's
	// length property.
	NParams uint32
	// Length is the length property.
	Length uint32
	// NLocals is the number of local slots the frame needs.
	NLocals uint32
	// SourceTag is the source the code came from (see CallSite).
	SourceTag uint32
	// IsAsync marks an async function.
	IsAsync bool
	// IsGenerator marks a generator function.
	IsGenerator bool
	// IsArrow marks an arrow function.
	IsArrow bool
	// IsProgram marks the program body.
	IsProgram bool
	// IsModuleEntry marks the top-level entry of a synchronous compiled module.
	IsModuleEntry bool
	// Class is ClassNone, ClassBase or ClassDerived.
	Class uint8
	// Home marks an arrow that reads its method's home object, taken when it is made.
	Home bool
	// NeedsExtra keeps arguments beyond NParams, for rest parameters and arguments.
	NeedsExtra bool
	// Implicit marks a class's implicit constructor, whose frame never shows in a stack.
	Implicit bool
}

// Source returns the function's source index: 0 for the main program, n for
// the nth loaded module.
func (p *FuncProto) Source() uint32 { return CallSiteFromTag(p.SourceTag, 0).Source() }

// meta returns the function's metadata, or the empty metadata.
func (p *FuncProto) meta() *ProtoMeta {
	if p.Meta == nil {
		return EmptyProtoMeta()
	}
	return p.Meta
}

// Atoms returns the atoms the function names: its own name, then the keys and
// binding names of its instructions in order.
func (p *FuncProto) Atoms() []Atom {
	atoms := []Atom{p.Name}
	for i := range p.Code {
		if field := atomOperand(&p.Code[i]); field != nil {
			atoms = append(atoms, Atom(*field))
		}
	}
	return atoms
}

// Callee returns the name of the callee of the call or new instruction at at.
func (p *FuncProto) Callee(at int) (string, bool) {
	callees := p.meta().Callees
	i := sort.Search(len(callees), func(i int) bool { return int64(callees[i].PC) >= int64(at) })
	if i == len(callees) || int64(callees[i].PC) != int64(at) {
		return "", false
	}
	return callees[i].Name, true
}

// Site returns where an error the instruction at at raised points, for an
// error that names part site of its member expression. It reports false when
// the instruction has no member site or site is SiteInstruction.
func (p *FuncProto) Site(at int, site Site) (uint32, bool) {
	sites := p.meta().Sites
	i := sort.Search(len(sites), func(i int) bool { return int64(sites[i].PC) >= int64(at) })
	if i == len(sites) || int64(sites[i].PC) != int64(at) {
		return 0, false
	}
	switch site {
	case SiteObject:
		return sites[i].Offsets[0], true
	case SiteKey:
		return sites[i].Offsets[1], true
	default:
		return 0, false
	}
}
