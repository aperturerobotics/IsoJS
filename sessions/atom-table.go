package sessions

import (
	"fmt"
	"strconv"
)

// AtomTable interns strings to compact Atom IDs.
type AtomTable struct {
	// Bufs is the interned strings, indexed by atom.
	Bufs []AtomBuf
	// Map is the atom of each interned string.
	Map map[string]Atom
}

// NewAtomTable creates an AtomTable with well-known symbol slots reserved.
func NewAtomTable() *AtomTable {
	bufs := make([]AtomBuf, int(SymLast)+1)
	bufs[0] = AtomBuf{Text: "", ASCII: true}
	for i := 1; i < len(bufs); i++ {
		bufs[i] = AtomBuf{Text: fmt.Sprintf("Symbol(%d)", i), ASCII: true}
	}
	return &AtomTable{
		Bufs: bufs,
		Map:  make(map[string]Atom),
	}
}

// Intern returns the Atom for s, allocating a new entry if needed.
func (t *AtomTable) Intern(s string) Atom {
	// Return existing atom if present, otherwise append a new entry and record ASCII status.
	if a, ok := t.Map[s]; ok {
		return a
	}
	a := Atom(len(t.Bufs))
	t.Bufs = append(t.Bufs, AtomBuf{Text: s, ASCII: isASCII(s)})
	t.Map[s] = a
	return a
}

// Text returns the string associated with atom a.
func (t *AtomTable) Text(a Atom) string {
	if int(a) < len(t.Bufs) {
		return t.Bufs[a].Text
	}
	return ""
}

// Index parses a canonical non-negative array index key (0 .. MaxArrayLen-1).
func (t *AtomTable) Index(a Atom) (uint32, bool) {
	// Reject empty text and leading zeros, which are not canonical indexes, then
	// parse base 10 and require the value to stay below MaxArrayLen.
	s := t.Text(a)
	if len(s) == 0 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n >= MaxArrayLen {
		return 0, false
	}
	return uint32(n), true
}
