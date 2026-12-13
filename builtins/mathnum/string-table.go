package builtins

import (
	"unicode/utf16"
)

// StringTable stores and interns strings for a VM instance.
type StringTable struct {
	entries []StrRef
	intern  map[string]StrID
}

// NewStringTable creates an initialized StringTable with the empty string at index 0.
func NewStringTable() *StringTable {
	t := &StringTable{
		intern: make(map[string]StrID),
	}
	t.InternStatic("")
	return t
}

// InternStatic interns a valid UTF-8 string and returns its StrID.
func (t *StringTable) InternStatic(s string) StrID {
	// Return the existing id for a known string, otherwise append an entry and
	// index it.
	if id, ok := t.intern[s]; ok {
		return id
	}
	ascii := isASCII(s)
	id := StrID(len(t.entries))
	t.entries = append(t.entries, StrRef{
		Text:  s,
		ASCII: ascii,
	})
	t.intern[s] = id
	return id
}

// Alloc allocates a valid UTF-8 string and returns its StrID.
func (t *StringTable) Alloc(s string) StrID {
	return t.InternStatic(s)
}

// AllocUnits allocates a string from UTF-16 code units, preserving lone surrogates.
func (t *StringTable) AllocUnits(units []uint16) StrID {
	// Return the empty string for no units, then scan the units for non-ASCII
	// units and unpaired surrogates.
	if len(units) == 0 {
		return t.InternStatic("")
	}
	ascii := true
	hasLone := false
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= ASCIIBound {
			ascii = false
		}
		if isHighSurrogate(u) {
			if i+1 < len(units) && isLowSurrogate(units[i+1]) {
				i++
			} else {
				hasLone = true
			}
		} else if isLowSurrogate(u) {
			hasLone = true
		}
	}

	// Intern the text directly when it is ASCII, or when it has no unpaired
	// surrogates.
	if ascii {
		buf := make([]byte, len(units))
		for i, u := range units {
			buf[i] = byte(u)
		}
		return t.InternStatic(string(buf))
	}
	if !hasLone {
		return t.InternStatic(string(utf16.Decode(units)))
	}

	// Otherwise append an entry that keeps the code units, because the UTF-8 text
	// cannot hold the unpaired surrogates.
	copied := make([]uint16, len(units))
	copy(copied, units)
	lossy := string(utf16.Decode(copied))
	id := StrID(len(t.entries))
	t.entries = append(t.entries, StrRef{
		Text:  lossy,
		ASCII: false,
		units: copied,
		wtf:   true,
	})
	return id
}

// SRef returns the StrRef for id.
func (t *StringTable) SRef(id StrID) StrRef {
	if int(id) >= len(t.entries) {
		return StrRef{ASCII: true}
	}
	return t.entries[id]
}

// Text returns the UTF-8 text for id.
func (t *StringTable) Text(id StrID) string {
	return t.SRef(id).Text
}

// IsWTF reports whether id contains unpaired UTF-16 surrogates.
func (t *StringTable) IsWTF(id StrID) bool {
	return t.SRef(id).wtf
}
