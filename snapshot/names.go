package snapshot

// Names caches frequently used interned Atoms in a VM.
type Names struct {
	// Length is the atom for "length".
	Length Atom
	// Message is the atom for "message".
	Message Atom
	// Name is the atom for "name".
	Name Atom
}
