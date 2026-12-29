package compiler

// Strings interns identifier and property names into dense Atom IDs.
type Strings struct {
	list  []string
	index map[string]Atom
}

// Intern returns the Atom for s, inserting it if not already present.
func (s *Strings) Intern(str string) Atom {
	// Return existing atom or append a new interned entry.
	if s.index == nil {
		s.index = make(map[string]Atom, 32)
		if s.list == nil {
			s.list = make([]string, 0, 32)
		}
	}
	if a, ok := s.index[str]; ok {
		return a
	}
	a := Atom(len(s.list))
	s.list = append(s.list, str)
	s.index[str] = a
	return a
}

// internBytes returns the Atom for b without allocating a string when b is
// already interned.
func (s *Strings) internBytes(b []byte) Atom {
	// Look up b without allocating a string, interning a new copy only on miss.
	if s.index == nil {
		s.index = make(map[string]Atom, 32)
		if s.list == nil {
			s.list = make([]string, 0, 32)
		}
	}
	if a, ok := s.index[string(b)]; ok {
		return a
	}
	str := string(b)
	a := Atom(len(s.list))
	s.list = append(s.list, str)
	s.index[str] = a
	return a
}

// Text returns the string associated with atom a, or empty string if out of range.
func (s *Strings) Text(a Atom) string {
	if int(a) < 0 || int(a) >= len(s.list) {
		return ""
	}
	return s.list[a]
}

// Len returns the number of interned strings.
func (s *Strings) Len() int {
	return len(s.list)
}
