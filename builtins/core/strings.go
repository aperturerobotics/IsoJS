package core

// Strings interns runtime strings and atoms in append-only order.
type Strings struct {
	texts  []string
	byText map[string]Atom
	bufs   int
}

// NewStrings creates an empty string interner.
func NewStrings() Strings {
	return Strings{
		byText: make(map[string]Atom),
		bufs:   1,
	}
}

// Intern interns s and returns its Atom ID.
func (s *Strings) Intern(text string) Atom {
	// Create the lookup table on first use, return the existing atom for text, or
	// append text as a new atom.
	if s.byText == nil {
		s.byText = make(map[string]Atom)
		s.bufs = 1
	}
	if id, ok := s.byText[text]; ok {
		return id
	}
	id := Atom(len(s.texts))
	s.texts = append(s.texts, text)
	s.byText[text] = id
	return id
}

// InternStatic interns a static string literal and returns its Atom ID.
func (s *Strings) InternStatic(text string) Atom {
	return s.Intern(text)
}

// InternStr interns a string and returns it as a StrID.
func (s *Strings) InternStr(text string) StrID {
	return StrID(s.Intern(text))
}

// Lookup returns the Atom for text if already interned.
func (s *Strings) Lookup(text string) (Atom, bool) {
	if s.byText == nil {
		return 0, false
	}
	id, ok := s.byText[text]
	return id, ok
}

// Text returns the string for an Atom.
func (s *Strings) Text(a Atom) string {
	if int(a) >= len(s.texts) {
		return ""
	}
	return s.texts[a]
}

// StrText returns the string for a StrID.
func (s *Strings) StrText(id StrID) string {
	return s.Text(Atom(id))
}

// Counts returns the internal buffer count and total interned string count.
func (s *Strings) Counts() (bufs int, count int) {
	return s.bufs, len(s.texts)
}

// Clone returns a deep copy of the interner.
func (s *Strings) Clone() Strings {
	texts := append([]string(nil), s.texts...)
	byText := make(map[string]Atom, len(s.byText))
	for k, v := range s.byText {
		byText[k] = v
	}
	return Strings{texts: texts, byText: byText, bufs: s.bufs}
}
