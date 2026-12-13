package host

// ArrayBuffer is the byte store behind ArrayBuffer, typed array and DataView objects.
type ArrayBuffer struct {
	Data     []byte
	Detached bool
	// MaxLen is the maximum length of a resizable buffer, or -1 for a fixed one.
	MaxLen int
}
