package bytecode

import (
	psstrings "github.com/aperturerobotics/isojs/strings"
	"github.com/aperturerobotics/isojs/value"
)

// Program is the compiled bytecode bundle returned by Compile.
type Program struct {
	// Protos lists the function prototypes.
	Protos []*FuncProto
	// Consts is the constant pool.
	Consts []value.Value
	// BigInts binds constant pool indices to BigInt values.
	BigInts []BigIntConst
	// Globals lists the global name atoms.
	Globals []psstrings.Atom
	// Templates lists the tagged template sites.
	Templates []TemplateSite
	// NamesConstructor reports whether the program names the constructors it
	// defines.
	NamesConstructor bool
}
