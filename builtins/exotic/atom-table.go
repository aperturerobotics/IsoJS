package exotic

// AtomTable maps interned Atom IDs to their string text.
type AtomTable struct {
	entries []string
	index   map[string]Atom
}

// NewAtomTable creates an empty AtomTable.
func NewAtomTable() *AtomTable {
	return &AtomTable{
		index: make(map[string]Atom),
	}
}

// Intern returns the Atom for s, assigning a new ID if not yet present.
func (t *AtomTable) Intern(s string) Atom {
	// Return the existing atom when the string has already been interned.
	if id, ok := t.index[s]; ok {
		return id
	}

	// Allocate and index a new atom ID for unseen strings.
	id := Atom(len(t.entries))
	t.entries = append(t.entries, s)
	t.index[s] = id
	return id
}

// Text returns the string associated with id.
func (t *AtomTable) Text(id Atom) string {
	return t.entries[id]
}
