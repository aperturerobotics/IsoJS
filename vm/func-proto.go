package vm

// FuncProto holds the compiled bytecode and metadata for a function.
type FuncProto struct {
	// Name is the function's name property until a definition replaces it.
	Name Atom
	// Code is the instruction stream.
	Code []Op
	// Params counts the formal parameters, including defaults and rest.
	Params uint32
	// Length is the function's length property: the parameters before the
	// first default or rest parameter.
	Length uint32
	// Locals counts the frame's local slots.
	Locals uint32
	// Captures lists the upvalues a closure of this prototype captures.
	Captures []Capture
	// IsAsync marks an async function.
	IsAsync bool
	// IsGen marks a generator function.
	IsGen bool
	// IsArrow marks an arrow function, which has no this of its own.
	IsArrow bool
	// IsCtor marks a class constructor.
	IsCtor bool
	// IsDerived marks the constructor of a class with an extends clause, which
	// receives its new target as this and binds this when super() returns.
	IsDerived bool
	// NoExtra marks a function that reads neither arguments nor new.target,
	// so its frame skips the extra state.
	NoExtra bool
	// Source identifies the source unit; 0 is the top-level program.
	Source uint32
	// Src points to the text of the program this prototype was compiled
	// from, shared by every prototype of that program, or is nil when the
	// text was not retained.
	Src *string
	// Span is the start and end byte offsets of the function's text in Src;
	// an empty span, as the program body has, keeps no text.
	Span [2]uint32
	// Callees pairs the code index of each call or new instruction with the
	// atom naming its callee in errors, sorted by code index.
	Callees [][2]uint32
	// ICSlots holds the inline cache slots of property reads.
	ICSlots []ICSlot
	// InstProps is, for a class constructor, the most own properties an
	// instance it constructed as the new target held when construction
	// returned, capped at maxInstProps. The base constructor reserves that
	// many property slots in each new instance, so adding the fields and
	// this.x writes never regrows the list. It is a hint: 0 reserves nothing,
	// and a wrong value costs only capacity.
	InstProps uint32
	// Pos holds the source offset in Src of each instruction, parallel to
	// Code, for the sites an error's stack names.
	Pos []uint32
	// Sites pairs the code index of each member or call instruction whose
	// object or key starts elsewhere than its Pos with the offsets of that
	// object and key, sorted by code index (see FuncProto.siteAt).
	Sites [][3]uint32
	// IsEntry marks the top-level body of the program or of a module, whose
	// stack line has no name.
	IsEntry bool
	// Implicit marks a prototype a stack leaves out: a synthesized one, such
	// as a default class constructor, or one compiled from an internal prelude.
	Implicit bool
}

// inlineCall reports whether a plain call may push p's frame directly: async
// functions and generators need a coroutine, and a class constructor refuses
// any call but construction.
func (p *FuncProto) inlineCall() bool {
	return !p.IsAsync && !p.IsGen && !p.IsCtor
}

// literalIC returns the inline cache slot idx an OpNewLiteral names, or nil
// when p has no such slot, as for code compiled before literals took one.
func (p *FuncProto) literalIC(idx uint32) *ICSlot {
	if uint(idx) >= uint(len(p.ICSlots)) {
		return nil
	}
	return &p.ICSlots[idx]
}
