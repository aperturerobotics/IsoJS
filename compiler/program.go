package compiler

import "math/big"

// Program is the output of compiling a JavaScript or TypeScript source unit.
type Program struct {
	// Source is the compiled text; each prototype's Meta.Text indexes it.
	Source string
	// Protos lists the function prototypes; index 0 is the top-level program.
	Protos []*FuncProto
	// Consts is the constant pool referenced by OpConst, OpArithK,
	// OpConstArithLocal, OpGetElemConcat and OpRegExp.
	Consts []Value
	// BigInts lists the BigInt literals in order of appearance.
	BigInts []*big.Int
	// BigIntSlots holds, for each BigInts entry, the Consts slot reserved for
	// it; the loader replaces that placeholder with the BigInt value.
	BigIntSlots []uint32
	// Globals lists the global names referenced by global slot instructions, indexed by slot.
	Globals []Atom
	// Templates lists the tagged-template sites referenced by OpTemplate.
	Templates []TemplateSite
	// NamesConstructor reports that compilation interned the name constructor, for example by defining a class constructor.
	NamesConstructor bool
}
