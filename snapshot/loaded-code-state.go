package snapshot

// LoadedCodeState tracks dynamically loaded modules in a VM.
type LoadedCodeState struct {
	Sources []*ModuleSource
	Loads   []uint32
}
