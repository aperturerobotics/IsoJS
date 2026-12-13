package std

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// SecretErrorKind classifies secret reveal errors.
type SecretErrorKind uint8

const (
	SecretUnknown SecretErrorKind = iota
	SecretNotText
)

// SecretError reports why secret handles could not be revealed.
type SecretError struct {
	Kind   SecretErrorKind
	Handle string
}

// Error implements the error interface.
func (e *SecretError) Error() string {
	if e.Kind == SecretNotText {
		return "a secret that is not UTF-8 text stands inside a JSON string, which can only hold text"
	}
	return fmt.Sprintf("the secret handle %s has no value in this run", e.Handle)
}

// Encoding specifies how a secret's bytes are encoded into surrounding text.
type Encoding uint8

const (
	EncodingJSON Encoding = iota
	EncodingForm
	EncodingURL
)

// SyntaxKind identifies the surrounding document format for secret revelation.
type SyntaxKind uint8

const (
	SyntaxRaw SyntaxKind = iota
	SyntaxURL
	SyntaxJSON
	SyntaxForm
	SyntaxMultipart
)

// Syntax describes how secret handles should be encoded when revealed into outgoing text.
type Syntax struct {
	Kind     SyntaxKind
	Boundary string
}

// RawSyntax returns a Syntax that writes secret bytes unchanged.
func RawSyntax() Syntax { return Syntax{Kind: SyntaxRaw} }

// URLSyntax returns a Syntax that percent-encodes secret bytes.
func URLSyntax() Syntax { return Syntax{Kind: SyntaxURL} }

// JSONSyntax returns a Syntax that JSON-escapes handles appearing inside JSON strings.
func JSONSyntax() Syntax { return Syntax{Kind: SyntaxJSON} }

// FormSyntax returns a Syntax that form-encodes secret bytes.
func FormSyntax() Syntax { return Syntax{Kind: SyntaxForm} }

// MultipartSyntax returns a Syntax for a multipart body with the given boundary.
func MultipartSyntax(boundary string) Syntax {
	return Syntax{Kind: SyntaxMultipart, Boundary: boundary}
}

// SyntaxOfContentType determines the Syntax for an HTTP Content-Type header value.
func SyntaxOfContentType(contentType string) Syntax {
	// Parse media type essence and optional multipart boundary parameter.
	parts := strings.Split(contentType, ";")
	essence := strings.ToLower(strings.TrimSpace(parts[0]))
	if essence == "application/json" || strings.HasSuffix(essence, "+json") {
		return JSONSyntax()
	}
	if essence == "application/x-www-form-urlencoded" {
		return FormSyntax()
	}
	if strings.HasPrefix(essence, "multipart/") {
		for _, param := range parts[1:] {
			name, value, ok := strings.Cut(param, "=")
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(name), "boundary") {
				b := strings.Trim(strings.TrimSpace(value), "\"")
				if b != "" {
					return MultipartSyntax(b)
				}
			}
		}
	}
	return RawSyntax()
}

func (s Syntax) at(seen []byte) (Encoding, bool) {
	// Determine the encoding required at the current position in seen text.
	switch s.Kind {
	case SyntaxRaw:
		return 0, false
	case SyntaxURL:
		return EncodingURL, true
	case SyntaxForm:
		return EncodingForm, true
	case SyntaxJSON:
		if insideJSONString(seen) {
			return EncodingJSON, true
		}
		return 0, false
	case SyntaxMultipart:
		mark := []byte("--" + s.Boundary)
		pos := bytes.LastIndex(seen, mark)
		if pos < 0 {
			return 0, false
		}
		part := seen[pos+len(mark):]
		split := bytes.Index(part, []byte("\r\n\r\n"))
		if split < 0 {
			return 0, false
		}
		headers := string(part[:split])
		var ct string
		for _, line := range strings.Split(headers, "\n") {
			line = strings.TrimRight(line, "\r")
			name, val, ok := strings.Cut(line, ":")
			if ok && strings.EqualFold(strings.TrimSpace(name), "content-type") {
				ct = strings.TrimSpace(val)
				break
			}
		}
		if ct == "" {
			return 0, false
		}
		inner := SyntaxOfContentType(ct)
		if inner.Kind == SyntaxMultipart {
			return 0, false
		}
		return inner.at(part[split+4:])
	default:
		return 0, false
	}
}

func insideJSONString(text []byte) bool {
	// Scan JSON bytes to track whether the end position is inside a quoted string.
	inside := false
	escaped := false
	for _, b := range text {
		if !inside {
			inside = b == '"'
		} else if escaped {
			escaped = false
		} else if b == '\\' {
			escaped = true
		} else if b == '"' {
			inside = false
		}
	}
	return inside
}

func appendPercent(out []byte, b byte) []byte {
	const hexDigits = "0123456789ABCDEF"
	return append(out, '%', hexDigits[b>>4], hexDigits[b&0x0F])
}

func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func encodeSecret(data []byte, enc Encoding) ([]byte, error) {
	// Encode secret bytes according to the requested target syntax.
	out := make([]byte, 0, len(data)+8)
	switch enc {
	case EncodingJSON:
		if !utf8.Valid(data) {
			return nil, &SecretError{Kind: SecretNotText}
		}
		for _, r := range string(data) {
			switch r {
			case '"':
				out = append(out, '\\', '"')
			case '\\':
				out = append(out, '\\', '\\')
			case '\n':
				out = append(out, '\\', 'n')
			case '\r':
				out = append(out, '\\', 'r')
			case '\t':
				out = append(out, '\\', 't')
			default:
				if r < 0x20 {
					out = append(out, fmt.Sprintf("\\u%04x", r)...)
				} else {
					out = utf8.AppendRune(out, r)
				}
			}
		}
	case EncodingForm:
		for _, b := range data {
			switch {
			case b == ' ':
				out = append(out, '+')
			case b == '*' || b == '-' || b == '.' || b == '_' || isASCIIAlnum(b):
				out = append(out, b)
			default:
				out = appendPercent(out, b)
			}
		}
	case EncodingURL:
		for _, b := range data {
			if b == '-' || b == '.' || b == '_' || b == '~' || isASCIIAlnum(b) {
				out = append(out, b)
			} else {
				out = appendPercent(out, b)
			}
		}
	}
	return out, nil
}

// Encoded applies each encoding in encodings in order (innermost first) to data.
func Encoded(data []byte, encodings []Encoding) ([]byte, error) {
	// Copy input and iteratively apply each encoding layer.
	out := append([]byte(nil), data...)
	for _, enc := range encodings {
		next, err := encodeSecret(out, enc)
		if err != nil {
			return nil, err
		}
		out = next
	}
	return out, nil
}

// Piece is either plain text or a secret handle found inside outgoing data.
type Piece struct {
	IsSecret  bool
	Text      []byte
	Bytes     []byte
	Encodings []Encoding
}

// Revealed holds outgoing bytes with all secret handles substituted, plus the secret values
// that were written so callers can redact them from values returned to a VM.
type Revealed struct {
	Bytes   []byte
	Secrets [][]byte
}

// PlainRevealed constructs a Revealed containing plain data with no secrets.
func PlainRevealed(data []byte) Revealed {
	return Revealed{
		Bytes: append([]byte(nil), data...),
	}
}

// Zero clears all secret byte buffers held by Revealed.
func (r *Revealed) Zero() {
	clear(r.Bytes)
	for i := range r.Secrets {
		clear(r.Secrets[i])
	}
}

// Secrets defines the embedder boundary for splitting, revealing, and sealing secret handles.
type Secrets interface {
	Split(data []byte) ([]Piece, error)
	Reveal(data []byte) (Revealed, error)
	RevealAs(data []byte, syntax Syntax) (Revealed, error)
	Seal(data []byte) string
}

// RevealIn substitutes all secret handles found by s in data according to syntax.
func RevealIn(s Secrets, data []byte, syntax Syntax) (Revealed, error) {
	// Split data into plain and secret pieces, tracking plain text seen so far for context.
	pieces, err := s.Split(data)
	if err != nil {
		return Revealed{}, err
	}
	out := PlainRevealed(nil)
	var seen []byte
	for _, piece := range pieces {
		if !piece.IsSecret {
			out.Bytes = append(out.Bytes, piece.Text...)
			seen = append(seen, piece.Text...)
			continue
		}
		written, err := Encoded(piece.Bytes, piece.Encodings)
		if err != nil {
			return Revealed{}, err
		}
		if enc, ok := syntax.at(seen); ok {
			written, err = encodeSecret(written, enc)
			if err != nil {
				return Revealed{}, err
			}
		}
		out.Bytes = append(out.Bytes, written...)
		if !bytes.Equal(written, piece.Bytes) {
			out.Secrets = append(out.Secrets, written)
		}
		out.Secrets = append(out.Secrets, append([]byte(nil), piece.Bytes...))
	}
	return out, nil
}

const secretClose = "__"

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
