package bytecode

import (
	psstrings "github.com/aperturerobotics/isojs/strings"
)

// FuncProto is a compiled function, method, class initializer, or top-level program prototype.
type FuncProto struct {
	// IC is the inline cache table for the property accesses in Code.
	IC IC
	// Code is the instruction sequence.
	Code []Op
	// Meta holds out-of-line metadata.
	Meta *ProtoMeta
	// Name is the atom of the function's name.
	Name psstrings.Atom
	// NParams is the number of declared parameter slots.
	NParams uint32
	// Length is the value of the function's length property.
	Length uint32
	// NLocals is the number of local slots the frame needs.
	NLocals uint32
	// SourceTag identifies the source unit; it is ProgramSourceTag for user
	// source.
	SourceTag uint32
	// IsAsync marks an async function.
	IsAsync bool
	// IsGenerator marks a generator function.
	IsGenerator bool
	// IsArrow marks an arrow function.
	IsArrow bool
	// IsProgram marks the program body.
	IsProgram bool
	// IsModuleEntry marks the entry of a compiled module.
	IsModuleEntry bool
	// Class is ClassNone, ClassBase or ClassDerived.
	Class uint8
	// Home marks an arrow that reads its method's home object.
	Home bool
	// NeedsExtra keeps arguments beyond NParams, for rest parameters and
	// arguments.
	NeedsExtra bool
	// Implicit marks a class's implicit constructor, whose frame never shows in a
	// stack.
	Implicit bool
}
