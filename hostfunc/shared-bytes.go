package hostfunc

import "sync"

// SharedBytes is the byte buffer the views of one ArrayBuffer share across
// the host boundary. A runtime lends a program buffer's bytes to a synchronous
// call through it and empties it when the call returns, so a view the host
// keeps past the call has no bytes.
type SharedBytes struct {
	mu   sync.Mutex
	data []byte
}

// NewSharedBytes returns a buffer holding data without copying it.
func NewSharedBytes(data []byte) *SharedBytes { return &SharedBytes{data: data} }

// Lend makes data the buffer's bytes, replacing any it held.
func (s *SharedBytes) Lend(data []byte) {
	s.mu.Lock()
	s.data = data
	s.mu.Unlock()
}

// Take returns the buffer's bytes and leaves it empty.
func (s *SharedBytes) Take() []byte {
	// Hand over the bytes under the lock and leave none behind.
	s.mu.Lock()
	defer s.mu.Unlock()
	data := s.data
	s.data = nil
	return data
}
