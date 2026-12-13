package host

// ArrayBuffer is the byte store behind ArrayBuffer, typed array and DataView objects.
type ArrayBuffer struct {
	// Data is the buffer content; nil once detached.
	Data []byte
	// Detached reports that the buffer was transferred and has no content.
	Detached bool
	// MaxLen is the maximum length of a resizable buffer, or -1 for a fixed one.
	MaxLen int
}
