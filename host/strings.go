package host

// Strings is the string and atom table: string buffers addressed by StrID and
// interned property-key atoms addressed by Atom.
type Strings struct {
	bufs    []string
	atoms   []string
	atomIdx map[string]Atom
	// builtinBufs and builtinAtoms mark the strings and atoms the runtime made
	// for itself, which the heap measurement does not count.
	builtinBufs  []bool
	builtinAtoms []bool
}

// Intern returns the atom for s, interning it on first use.
func (s *Strings) Intern(text string) Atom {
	// Return the existing atom for the text, otherwise assign the next one.
	if a, ok := s.atomIdx[text]; ok {
		return a
	}
	a := SymLast + 1 + Atom(len(s.atoms))
	s.atoms = append(s.atoms, text)
	s.atomIdx[text] = a
	return a
}

// Lookup returns the atom for text when it is already interned.
func (s *Strings) Lookup(text string) (Atom, bool) {
	a, ok := s.atomIdx[text]
	return a, ok
}

// Alloc stores a new string buffer and returns its id.
func (s *Strings) Alloc(text string) StrID {
	if text == "" {
		return 0
	}
	s.bufs = append(s.bufs, text)
	return StrID(len(s.bufs) - 1)
}

// Get returns the text of a string buffer, or "" for an unknown id.
func (s *Strings) Get(id StrID) string {
	if int(id) >= len(s.bufs) {
		return ""
	}
	return s.bufs[id]
}

// AtomStr returns the text an atom names: the string for a string atom, the
// description for a well-known symbol, or "" otherwise.
func (s *Strings) AtomStr(a Atom) string {
	if a <= SymLast {
		return wellKnownSymbols[a]
	}
	idx := int(a - SymLast - 1)
	if idx >= len(s.atoms) {
		return ""
	}
	return s.atoms[idx]
}

// Len returns the number of string buffers.
func (s *Strings) Len() int { return len(s.bufs) }

// AtomCount returns the number of interned string atoms.
func (s *Strings) AtomCount() int { return len(s.atoms) }

// ByteLen returns the UTF-8 byte length of a string buffer.
func (s *Strings) ByteLen(id StrID) uint64 { return uint64(len(s.Get(id))) }

// UTF16Len returns the length of a string buffer in UTF-16 code units.
func (s *Strings) UTF16Len(id StrID) uint64 { return UTF16Len(s.Get(id)) }

// SetBuiltin marks a string buffer as the runtime's own.
func (s *Strings) SetBuiltin(id StrID) { s.builtinBufs = setMark(s.builtinBufs, int(id)) }

// IsBuiltin reports whether a string buffer is the runtime's own.
func (s *Strings) IsBuiltin(id StrID) bool { return int(id) < len(s.builtinBufs) && s.builtinBufs[id] }

// SetAtomBuiltin marks a string atom as the runtime's own.
func (s *Strings) SetAtomBuiltin(a Atom) {
	if a > SymLast {
		s.builtinAtoms = setMark(s.builtinAtoms, int(a-SymLast-1))
	}
}

// IsAtomBuiltin reports whether a string atom is the runtime's own.
func (s *Strings) IsAtomBuiltin(a Atom) bool {
	i := int64(a) - int64(SymLast) - 1
	return i >= 0 && i < int64(len(s.builtinAtoms)) && s.builtinAtoms[i]
}
