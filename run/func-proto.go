package run

// FuncProto is a compiled function body.
type FuncProto struct {
	// Code is the function's opcode bytes.
	Code []Op
	// Meta is the function's source position metadata.
	Meta ProtoMeta
	// Name is the atom of the function's name.
	Name Atom
	// NParams is the number of declared parameters.
	NParams uint16
	// Length is the function's length property.
	Length uint16
	// NLocals is the number of local slots.
	NLocals uint16
	// SourceTag selects the module source the function came from, with 0 meaning
	// the program.
	SourceTag uint32
	// IsAsync is true for an async function.
	IsAsync bool
	// IsGenerator is true for a generator function.
	IsGenerator bool
	// IsArrow is true for an arrow function.
	IsArrow bool
	// IsProgram is true for the program's top level function.
	IsProgram bool
	// IsModuleEntry is true for a module's entry function.
	IsModuleEntry bool
	// Class is ClassNone, ClassBase or ClassDerived.
	Class uint8
	// Home is a flag serialized with the prototype, which this package only
	// stores.
	Home bool
	// NeedsExtra is a flag serialized with the prototype, which this package only
	// stores.
	NeedsExtra bool
	// Implicit is a flag serialized with the prototype, which this package only
	// stores.
	Implicit bool
}
