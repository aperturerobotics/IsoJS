package snapshot

import "maps"

// Strings is the VM string and atom interner table.
type Strings struct {
	// Bufs are the string buffers by id.
	Bufs []SavedStr
	// Atoms are the interned strings by atom.
	Atoms []string
	// AtomIndex maps an interned string to its atom.
	AtomIndex map[string]Atom
	// GC is the collection state of the string table.
	GC GCState
}

// NewStrings creates an empty Strings table.
func NewStrings() *Strings {
	return &Strings{
		AtomIndex: make(map[string]Atom),
	}
}

// Clone returns a deep copy of the Strings table.
func (s *Strings) Clone() *Strings {
	// Handle nil receiver by returning an empty table.
	if s == nil {
		return NewStrings()
	}
	idx := maps.Clone(s.AtomIndex)
	if idx == nil {
		idx = make(map[string]Atom)
	}
	return &Strings{
		Bufs:      append([]SavedStr(nil), s.Bufs...),
		Atoms:     append([]string(nil), s.Atoms...),
		AtomIndex: idx,
		GC:        s.GC.Clone(),
	}
}

// Intern returns the Atom for name, creating one if it does not yet exist.
func (s *Strings) Intern(name string) Atom {
	// Return existing atom if already interned, otherwise assign the next ID.
	if a, ok := s.AtomIndex[name]; ok {
		return a
	}
	a := SymLast + 1 + Atom(len(s.Atoms))
	s.Atoms = append(s.Atoms, name)
	s.AtomIndex[name] = a
	return a
}

// Lookup returns the Atom for name if interned.
func (s *Strings) Lookup(name string) (Atom, bool) {
	a, ok := s.AtomIndex[name]
	return a, ok
}

// AddString appends a string buffer and returns its StrID.
func (s *Strings) AddString(text string, builder, builtin bool) StrID {
	id := StrID(len(s.Bufs))
	s.Bufs = append(s.Bufs, SavedStr{Text: text, Builder: builder, Builtin: builtin})
	return id
}

// Counts returns the current (bufs, atoms) lengths.
func (s *Strings) Counts() (int, int) {
	if s == nil {
		return 0, 0
	}
	return len(s.Bufs), len(s.Atoms)
}

// SaveFrom returns string buffers and atom names added after base counts.
func (s *Strings) SaveFrom(baseBufs, baseAtoms int) ([]SavedStr, []string) {
	// Slice out buffers and atoms appended after the base snapshot boundary.
	var texts []SavedStr
	if baseBufs < len(s.Bufs) {
		texts = append([]SavedStr(nil), s.Bufs[baseBufs:]...)
	}
	var atoms []string
	if baseAtoms < len(s.Atoms) {
		atoms = append([]string(nil), s.Atoms[baseAtoms:]...)
	}
	return texts, atoms
}

// RestoreFrom appends saved string buffers and atom names onto the table.
func (s *Strings) RestoreFrom(baseBufs, baseAtoms int, texts []SavedStr, atoms []string) {
	// Keep the baseline string buffers, truncating anything created after them, then append the saved ones.
	if baseBufs <= len(s.Bufs) {
		s.Bufs = append(s.Bufs[:baseBufs], texts...)
	} else {
		s.Bufs = append(s.Bufs, texts...)
	}

	// Keep the baseline atoms and rebuild the reverse index over them.
	if baseAtoms <= len(s.Atoms) {
		s.Atoms = s.Atoms[:baseAtoms]
	}
	if s.AtomIndex == nil {
		s.AtomIndex = make(map[string]Atom, len(s.Atoms)+len(atoms))
	} else {
		clear(s.AtomIndex)
	}
	for i, name := range s.Atoms {
		s.AtomIndex[name] = SymLast + 1 + Atom(i)
	}
	for _, name := range atoms {
		s.Intern(name)
	}
}
