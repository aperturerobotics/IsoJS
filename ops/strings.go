package ops

import (
	"github.com/aperturerobotics/isojs/value"
)

// Strings interns property keys and stores string contents. Every atom owns
// one string; strings made at run time need not be atoms.
type Strings struct {
	texts   []string
	atomStr []StrID
	index   []int64
	byText  map[string]Atom
}

// NewStrings returns an interner with the well-known symbols reserved.
func NewStrings() *Strings {
	s := &Strings{
		texts:  []string{""},
		byText: make(map[string]Atom),
	}
	for a := Atom(0); a <= SymLast; a++ {
		s.atomStr = append(s.atomStr, s.AllocStr(symbolDescription(a)))
		s.index = append(s.index, -1)
	}
	return s
}

// Intern returns the atom for text, creating it on first use.
func (s *Strings) Intern(text string) Atom {
	// Reuse an existing atom, otherwise store the text and cache its array index.
	if a, ok := s.byText[text]; ok {
		return a
	}
	a := Atom(len(s.atomStr))
	s.atomStr = append(s.atomStr, s.AllocStr(text))
	idx := int64(-1)
	if i, ok := value.IndexOfKey(text); ok {
		idx = int64(i)
	}
	s.index = append(s.index, idx)
	s.byText[text] = a
	return a
}

// InternID returns the atom for the contents of string id.
func (s *Strings) InternID(id StrID) Atom { return s.Intern(s.Get(id)) }

// Lookup returns the atom for text without creating one.
func (s *Strings) Lookup(text string) (Atom, bool) {
	a, ok := s.byText[text]
	return a, ok
}

// AllocStr stores text as a new, uninterned string.
func (s *Strings) AllocStr(text string) StrID {
	s.texts = append(s.texts, text)
	return StrID(len(s.texts) - 1)
}

// Get returns the contents of string id.
func (s *Strings) Get(id StrID) string {
	if int(id) >= len(s.texts) {
		return ""
	}
	return s.texts[id]
}

// AtomStr returns the string owned by atom a.
func (s *Strings) AtomStr(a Atom) StrID {
	if int(a) >= len(s.atomStr) {
		return NoStr
	}
	return s.atomStr[a]
}

// Text returns the text of atom a.
func (s *Strings) Text(a Atom) string { return s.Get(s.AtomStr(a)) }

// Index returns the array index atom a spells, if it is a canonical one.
func (s *Strings) Index(a Atom) (uint32, bool) {
	if int(a) >= len(s.index) || s.index[a] < 0 {
		return 0, false
	}
	return uint32(s.index[a]), true
}
