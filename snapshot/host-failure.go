package snapshot

import (
	"unsafe"
)

// HostFailure describes a fatal runtime failure crossing the host boundary.
type HostFailure struct {
	Kind        string
	Message     HostString
	Suggestions []HostString
}

// HeapBytes returns the approximate heap allocation of a HostFailure.
func (f HostFailure) HeapBytes() uint64 {
	// Sum kind, message, and suggestions slice allocations.
	total := uint64(len(f.Kind)) + f.Message.HeapBytes()
	total += uint64(cap(f.Suggestions)) * uint64(unsafe.Sizeof(HostString{}))
	for _, s := range f.Suggestions {
		total += s.HeapBytes()
	}
	return total
}
