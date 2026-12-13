package sessions

// AtomBuf stores interned string metadata.
type AtomBuf struct {
	// Text is the interned string.
	Text string
	// ASCII is set when Text holds only ASCII characters.
	ASCII bool
}
