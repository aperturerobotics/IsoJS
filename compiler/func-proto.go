package compiler

// FuncProto is a compiled function, method, arrow, or top-level program prototype.
type FuncProto struct {
	// IC is the inline-cache table for the property accesses in Code.
	IC Ic
	// Code is the instruction sequence.
	Code []Op
	// Meta holds out-of-line metadata, or nil when none was recorded.
	Meta *ProtoMeta
	// Name is the atom of the function's name.
	Name Atom
	// NParams is the number of declared parameter slots.
	NParams uint32
	// Length is the value of the function's length property.
	Length uint32
	// NLocals is the number of local slots the frame needs.
	NLocals uint32
	// SourceTag identifies the source unit; it is ProgramSourceTag for top-level programs.
	SourceTag uint32
	// IsAsync reports an async function.
	IsAsync bool
	// IsGenerator reports a generator function.
	IsGenerator bool
	// IsArrow reports an arrow function, which has no own this or arguments.
	IsArrow bool
	// IsProgram reports a top-level program prototype.
	IsProgram bool
	// IsModuleEntry reports the entry prototype of a module.
	IsModuleEntry bool
	// Class is ClassBase or ClassDerived for a class constructor, otherwise zero.
	Class uint8
	// Home reports that the function uses super and needs a home object.
	Home bool
	// NeedsExtra reports that the function reads arguments or new.target and needs the extra frame state.
	NeedsExtra bool
	// Implicit marks a synthesized prototype that is not shown in stack traces.
	Implicit bool
}
