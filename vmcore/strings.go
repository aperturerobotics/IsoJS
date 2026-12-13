package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Strings is the string table. String ids and atoms share one numbering: an
// interned string's id is its atom, and the lowest ids are the well-known
// symbols' descriptions, which interning never returns.
type Strings struct {
	texts []string
	atoms map[string]object.Atom
}

// NewStrings returns a table holding only the well-known symbols.
func NewStrings() *Strings {
	s := &Strings{atoms: make(map[string]object.Atom)}
	s.texts = append(s.texts, wellKnownSymbolNames[:]...)
	return s
}

// Intern returns the atom for text, adding it if new.
func (s *Strings) Intern(text string) object.Atom {
	// An interned text keeps its atom; a new one takes the next id and is recorded
	// for lookup.
	if a, ok := s.atoms[text]; ok {
		return a
	}
	a := object.Atom(len(s.texts))
	s.texts = append(s.texts, text)
	s.atoms[text] = a
	return a
}

// InternStatic interns a name fixed in the source, such as a property name a
// built-in reads; it gives the same atom Intern does.
func (s *Strings) InternStatic(text string) object.Atom { return s.Intern(text) }

// Lookup returns the atom of text if it was interned.
func (s *Strings) Lookup(text string) (object.Atom, bool) {
	a, ok := s.atoms[text]
	return a, ok
}

// Alloc stores text as a new string without interning it.
func (s *Strings) Alloc(text string) value.StrId {
	id := value.StrId(len(s.texts))
	s.texts = append(s.texts, text)
	return id
}

// Text returns the text of a string id, or "" for an unknown id.
func (s *Strings) Text(id value.StrId) string {
	if int(id) < len(s.texts) {
		return s.texts[id]
	}
	return ""
}

// KeyText returns a property key as messages show it: a string key's text,
// or Symbol(description) for a symbol.
func (s *Strings) KeyText(a object.Atom) string {
	if IsSymbolAtom(a) {
		return "Symbol(" + s.texts[a] + ")"
	}
	return s.Text(a)
}

// Index returns the array index a key names, if it is a canonical one.
func (s *Strings) Index(a object.Atom) (uint32, bool) {
	if IsSymbolAtom(a) {
		return 0, false
	}
	return value.IndexOfKey(s.Text(a))
}
