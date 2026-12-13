package std

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"sync"
)

// MemorySecrets keeps sealed secret bytes in memory using per-instance random-tagged handles.
type MemorySecrets struct {
	open   string
	mu     sync.Mutex
	values [][]byte
}

// NewMemorySecrets creates a MemorySecrets instance with a fresh random handle tag.
func NewMemorySecrets() *MemorySecrets {
	var tag [8]byte
	_, _ = rand.Read(tag[:])
	return &MemorySecrets{
		open: fmt.Sprintf("__secret_%s_", hex.EncodeToString(tag[:])),
	}
}

// Split partitions data into plain text and secret pieces for handles created by this instance.
func (m *MemorySecrets) Split(data []byte) ([]Piece, error) {
	// Scan for handle markers and resolve each index against stored secret values.
	openBytes := []byte(m.open)
	closeBytes := []byte(secretClose)
	var out []Piece
	rest := data
	for {
		at := bytes.Index(rest, openBytes)
		if at < 0 {
			break
		}
		after := rest[at+len(openBytes):]
		end := bytes.Index(after, closeBytes)
		if end < 0 {
			break
		}
		id := string(after[:end])
		idx, err := strconv.Atoi(id)
		m.mu.Lock()
		var val []byte
		ok := err == nil && idx >= 0 && idx < len(m.values)
		if ok {
			val = append([]byte(nil), m.values[idx]...)
		}
		m.mu.Unlock()
		if !ok {
			return nil, &SecretError{Kind: SecretUnknown, Handle: id}
		}
		if at > 0 {
			out = append(out, Piece{Text: rest[:at]})
		}
		out = append(out, Piece{IsSecret: true, Bytes: val})
		rest = after[end+len(closeBytes):]
	}
	if len(rest) > 0 {
		out = append(out, Piece{Text: rest})
	}
	return out, nil
}

// Reveal replaces all secret handles in data with their raw bytes.
func (m *MemorySecrets) Reveal(data []byte) (Revealed, error) {
	return RevealIn(m, data, RawSyntax())
}

// RevealAs replaces all secret handles in data encoded for syntax.
func (m *MemorySecrets) RevealAs(data []byte, syntax Syntax) (Revealed, error) {
	return RevealIn(m, data, syntax)
}

// Seal stores a copy of secret bytes and returns its handle string.
func (m *MemorySecrets) Seal(data []byte) string {
	// Append a defensive copy and format the handle.
	copied := append([]byte(nil), data...)
	m.mu.Lock()
	idx := len(m.values)
	m.values = append(m.values, copied)
	m.mu.Unlock()
	return fmt.Sprintf("%s%d%s", m.open, idx, secretClose)
}
