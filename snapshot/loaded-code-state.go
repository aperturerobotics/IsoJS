package snapshot

// LoadedCodeState tracks dynamically loaded modules in a VM.
type LoadedCodeState struct {
	// Sources are the module sources loaded at run time.
	Sources []*ModuleSource
	// Loads lists the indices of the loaded sources.
	Loads []uint32
}
