package run

import "maps"

// Strings interns property keys as atoms; the lowest atoms are the well-known symbols.
type Strings struct {
	texts []string
	index map[string]Atom
}

// Intern returns the atom for s, adding it when new.
func (s *Strings) Intern(text string) Atom {
	// Return the existing atom for text, or assign the next atom after the
	// symbols.
	if a, ok := s.index[text]; ok {
		return a
	}
	a := Atom(len(s.texts)) + SymLast + 1
	s.texts = append(s.texts, text)
	s.index[text] = a
	return a
}

// InternStatic interns a constant key.
func (s *Strings) InternStatic(text string) Atom { return s.Intern(text) }

// Text returns an atom's text; a symbol reads as its description.
func (s *Strings) Text(a Atom) string {
	if a <= SymLast {
		return symbolDescriptions[a]
	}
	i := int(a - SymLast - 1)
	if i >= len(s.texts) {
		return ""
	}
	return s.texts[i]
}

// AtomText returns an atom's text.
func (s *Strings) AtomText(a Atom) string { return s.Text(a) }

// Len returns the number of atoms, symbols included.
func (s *Strings) Len() int { return len(s.texts) + int(SymLast) + 1 }

// Clone returns an independent copy of the table.
func (s *Strings) Clone() *Strings {
	idx := maps.Clone(s.index)
	if idx == nil {
		idx = make(map[string]Atom)
	}
	return &Strings{texts: append([]string(nil), s.texts...), index: idx}
}
