package std

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// SecretErrorKind classifies secret reveal errors.
type SecretErrorKind uint8

const (
	// SecretUnknown means the handle has no value in this run.
	SecretUnknown SecretErrorKind = iota
	// SecretNotText means a secret that is not UTF-8 text stands inside a JSON
	// string.
	SecretNotText
)

// SecretError reports why secret handles could not be revealed.
type SecretError struct {
	// Kind is the class of the failure.
	Kind SecretErrorKind
	// Handle is the handle that has no value.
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
	// EncodingJSON escapes a secret for the inside of a JSON string.
	EncodingJSON Encoding = iota
	// EncodingForm escapes a secret for a form-encoded body.
	EncodingForm
	// EncodingURL escapes a secret for a URL.
	EncodingURL
)

// SyntaxKind identifies the surrounding document format for secret revelation.
type SyntaxKind uint8

const (
	// SyntaxRaw writes secrets unchanged.
	SyntaxRaw SyntaxKind = iota
	// SyntaxURL percent-encodes secrets for a URL.
	SyntaxURL
	// SyntaxJSON escapes secrets that stand inside JSON strings.
	SyntaxJSON
	// SyntaxForm form-encodes secrets.
	SyntaxForm
	// SyntaxMultipart writes secrets in a multipart body.
	SyntaxMultipart
)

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

// PlainRevealed constructs a Revealed containing plain data with no secrets.
func PlainRevealed(data []byte) Revealed {
	return Revealed{
		Bytes: append([]byte(nil), data...),
	}
}

// Secrets defines the embedder boundary for splitting, revealing, and sealing secret handles.
type Secrets interface {
	// Split divides data into plain text and secret handle pieces.
	Split(data []byte) ([]Piece, error)
	// Reveal replaces every secret handle in data with its value.
	Reveal(data []byte) (Revealed, error)
	// RevealAs replaces every secret handle in data with its value, encoded for
	// the syntax at that position.
	RevealAs(data []byte, syntax Syntax) (Revealed, error)
	// Seal stores data as a secret and returns its handle.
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
