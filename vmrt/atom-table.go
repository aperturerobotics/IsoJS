package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// AtomTable is the per-VM string arena and property-key interner. String IDs
// are exposed as raw uint32 Value payloads so they can be read straight from
// Value.ID.
type AtomTable struct {
	strs *pstr.Strings
}

// NewAtomTable creates an interner whose first atoms are the well-known
// symbols, matching the pstr.Sym* constants.
func NewAtomTable() *AtomTable {
	t := &AtomTable{strs: pstr.New()}
	for _, a := range []pstr.Atom{pstr.SymIterator, pstr.SymAsyncIterator, pstr.SymToPrimitive, pstr.SymToStringTag} {
		t.strs.Intern(SymbolText(a))
	}
	return t
}

// Intern returns the atom for s, inserting it if needed.
func (t *AtomTable) Intern(s string) pstr.Atom { return t.strs.Intern(s) }

// InternStatic interns a compile-time constant key. It is equivalent to
// Intern; the separate name documents call sites using literal keys.
func (t *AtomTable) InternStatic(s string) pstr.Atom { return t.strs.Intern(s) }

// Text returns the canonical text of atom a.
func (t *AtomTable) Text(a pstr.Atom) string { return t.strs.Text(a) }

// AtomStr returns the string ID (a ValStr payload) backing atom a.
func (t *AtomTable) AtomStr(a pstr.Atom) uint32 { return uint32(t.strs.AtomStr(a)) }

// Alloc stores s as a fresh, non-interned string and returns its ID.
func (t *AtomTable) Alloc(s string) uint32 { return uint32(t.strs.Alloc(s)) }

// Get returns the run text of string id.
func (t *AtomTable) Get(id uint32) string { return t.strs.Get(pstr.StrID(id)) }

// IsWTF reports whether string id is carrier text holding unpaired surrogates
// (or escaped U+10FFFF), and therefore needs UTF-16 aware handling.
func (t *AtomTable) IsWTF(id uint32) bool { return pstr.HasMark(t.Get(id)) }
