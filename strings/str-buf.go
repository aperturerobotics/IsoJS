package strings

// StrBuf describes one string in a Strings arena. The text itself lives in
// Strings.Bufs; StrBuf records how it is stored.
type StrBuf struct {
	// ASCII reports whether the text holds only ASCII bytes.
	ASCII bool
	// Builder reports that only one local slot holds this string, so
	// PushInPlace may append to it.
	Builder bool

	builtin bool   // made by built-in setup (AllocStatic, SetBuiltin)
	grow    uint32 // index into Strings.grow, or noGrow
	off     uint32 // byte offset in the grow buffer
	length  uint32 // byte length in the grow buffer
	wtf     uint32 // index into Strings.wtf for a carrier, or noWTF
}

// IsWTF reports whether the text is a carrier backed by stored code units.
func (b StrBuf) IsWTF() bool { return b.wtf != noWTF }

// Grown reports whether the text is a range of a shared growable buffer.
func (b StrBuf) Grown() bool { return b.grow != noGrow }
