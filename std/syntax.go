package std

import (
	"bytes"
	"strings"
)

// Syntax describes how secret handles should be encoded when revealed into outgoing text.
type Syntax struct {
	// Kind is the document format.
	Kind SyntaxKind
	// Boundary is the multipart boundary, used when Kind is SyntaxMultipart.
	Boundary string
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
