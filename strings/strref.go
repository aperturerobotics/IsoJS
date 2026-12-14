package strings

// StrRef is a borrowed view of a string with its ASCII flag and, for a
// carrier, its UTF-16 code units, for code-unit arithmetic as JavaScript does
// it. Units is nil for a string that is not a carrier.
type StrRef struct {
	// S is the borrowed string text.
	S string
	// ASCII reports whether every code unit is below 0x80.
	ASCII bool
	// Units holds the UTF-16 code units of a carrier, and is nil otherwise.
	Units []uint16
}
