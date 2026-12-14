package strings

// Units16 iterates over the UTF-16 code units of a StrRef, reading either
// stored code units or encoding UTF-8 text on the fly.
type Units16 struct {
	units   []uint16 // stored code units of a carrier, or nil
	text    string   // remaining UTF-8 text when units is nil
	pending uint16   // low surrogate still to emit after an astral character
	hasPend bool
}
