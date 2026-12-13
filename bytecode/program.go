package bytecode

import (
	psstrings "github.com/aperturerobotics/isojs/strings"
	"github.com/aperturerobotics/isojs/value"
)

// Program is the compiled bytecode bundle returned by Compile.
type Program struct {
	Protos           []*FuncProto
	Consts           []value.Value
	BigInts          []BigIntConst
	Globals          []psstrings.Atom
	Templates        []TemplateSite
	NamesConstructor bool
}
