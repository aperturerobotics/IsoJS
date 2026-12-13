package bytecode

import (
	psstrings "github.com/aperturerobotics/isojs/strings"
)

// FuncProto is a compiled function, method, class initializer, or top-level program prototype.
type FuncProto struct {
	IC            IC
	Code          []Op
	Meta          *ProtoMeta
	Name          psstrings.Atom
	NParams       uint32
	Length        uint32
	NLocals       uint32
	SourceTag     uint32
	IsAsync       bool
	IsGenerator   bool
	IsArrow       bool
	IsProgram     bool
	IsModuleEntry bool
	Class         uint8
	Home          bool
	NeedsExtra    bool
	Implicit      bool
}
