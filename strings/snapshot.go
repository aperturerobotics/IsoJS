package strings

import "fmt"

// SavedStr is one string entry serialized in a snapshot.
type SavedStr struct {
	// Text is the string contents.
	Text string
	// Builder reports whether the string was created as an appendable builder.
	Builder bool
	// Builtin reports whether the string was made by built-in setup.
	Builtin bool
}

// SaveFrom returns the strings and atoms made after the given counts: each
// string's text and flags, and each atom's string (nil for a freed atom).
func (st *Strings) SaveFrom(bufs, atoms int) ([]SavedStr, []*StrID) {
	// Copy the string entries beyond the base.
	var texts []SavedStr
	for i := bufs; i < len(st.Bufs); i++ {
		id := StrID(i)
		m := st.buf(id)
		texts = append(texts, SavedStr{Text: st.Bufs[i], Builder: m.Builder, Builtin: m.builtin})
	}

	// Copy the atom mappings beyond the base, keeping freed slots as nil.
	var saved []*StrID
	for a := atoms; a < len(st.atomStr); a++ {
		if id := st.atomStr[a]; id != NoAtom {
			saved = append(saved, &id)
		} else {
			saved = append(saved, nil)
		}
	}
	return texts, saved
}

// Restore appends saved strings and atoms after the base this table has, each
// atom at its saved ID.
func (st *Strings) Restore(texts []SavedStr, atoms []*StrID) error {
	// Re-allocate strings so carriers get their code units back.
	for _, t := range texts {
		id := st.Alloc(t.Text)
		st.buf(id).Builder = t.Builder
		if t.Builtin {
			st.SetBuiltin(id)
		}
	}

	// Re-create atoms, rejecting dangling or duplicate ones.
	for _, p := range atoms {
		if p == nil {
			st.atomStr = append(st.atomStr, NoAtom)
			st.atomIndex = append(st.atomIndex, noIndex)
			continue
		}
		id := *p
		if !st.valid(id) {
			return fmt.Errorf("atom string %d does not exist", id)
		}
		text := st.Bufs[id]
		if _, dup := st.index[text]; dup {
			return fmt.Errorf("atom %q is saved twice", text)
		}
		st.insertAtom(text, id)
	}
	return nil
}
