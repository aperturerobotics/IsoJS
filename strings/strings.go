// Package strings holds the string and atom tables of a decoded module, and
// the carrier encoding of text that is not well-formed UTF-16 (see FromUnits).
package strings

import "math"

// StrID identifies a string of a module's table.
type StrID uint32

// StrId is an alias of StrID for callers using mixed-case naming.
type StrId = StrID

// Atom identifies an interned string of a module's table.
type Atom uint32

// Well-known symbol atoms of the shared base image. They are the only symbols,
// and every atom up to SymLast is one.
const (
	// SymIterator is the atom of Symbol.iterator.
	SymIterator Atom = 0
	// SymAsyncIterator is the atom of Symbol.asyncIterator.
	SymAsyncIterator Atom = 1
	// SymToPrimitive is the atom of Symbol.toPrimitive.
	SymToPrimitive Atom = 2
	// SymToStringTag is the atom of Symbol.toStringTag.
	SymToStringTag Atom = 3
	// SymLast is the last well-known symbol atom.
	SymLast Atom = SymToStringTag
)

// NoAtom is the StrID recorded for a freed (or restored-as-freed) atom slot.
const NoAtom StrID = math.MaxUint32

// baseImage holds the texts of the well-known symbols, in atom order: string i
// is the text of atom i. ModuleStrings layers its delta over it.
var baseImage = Base{
	"Symbol(Symbol.iterator)",
	"Symbol(Symbol.asyncIterator)",
	"Symbol(Symbol.toPrimitive)",
	"Symbol(Symbol.toStringTag)",
}

// Base is the table every module starts from.
type Base []string

// Counts returns the number of strings and atoms, which are the same.
func (b Base) Counts() (bufs, atoms int) { return len(b), len(b) }
