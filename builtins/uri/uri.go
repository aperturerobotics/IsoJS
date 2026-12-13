package uri

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/vm"
)

const (
	uriMarks    = "-_.!~*'()"
	uriReserved = ";/?:@&=+$,"
	hexDigits   = "0123456789ABCDEF"
)

// Setup registers encodeURI, encodeURIComponent, decodeURI, and decodeURIComponent
// as globals on the given VM.
func Setup(m *vm.VM) {
	// Register all four standard URI globals with arity 1.
	entries := []struct {
		name string
		fn   vm.HostFn
	}{
		{"encodeURI", encodeURIFn},
		{"encodeURIComponent", encodeURIComponentFn},
		{"decodeURI", decodeURIFn},
		{"decodeURIComponent", decodeURIComponentFn},
	}
	for _, e := range entries {
		v := m.NativeFunction(e.name, 1, e.fn, vm.Undef())
		m.Global(e.name, v)
	}
}

// EncodeURI percent-encodes s as a full URI, preserving reserved characters, marks, and '#'.
func EncodeURI(s string) (string, bool) {
	return encode(s, uriReserved+uriMarks+"#")
}

// EncodeURIComponent percent-encodes s as a URI component, preserving only unescaped marks.
func EncodeURIComponent(s string) (string, bool) {
	return encode(s, uriMarks)
}

// DecodeURI decodes percent-encoded UTF-8 sequences in s, leaving reserved escapes intact.
func DecodeURI(s string) (string, bool) {
	return decode(s, uriReserved+"#")
}

// DecodeURIComponent decodes all percent-encoded UTF-8 sequences in s.
func DecodeURIComponent(s string) (string, bool) {
	return decode(s, "")
}

func isASCIIAlnum(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

func encode(s string, keep string) (string, bool) {
	// Decode lone-surrogate-marked strings strictly; lone surrogates have no UTF-8 form.
	if vm.HasMark(s) {
		decoded, ok := vm.DecodeUTF16Strict(vm.UnitsOf(s))
		if !ok {
			return "", false
		}
		s = decoded
	}

	// Emit unescaped ASCII alphanumerics and kept runes; percent-encode all other UTF-8 bytes.
	var out strings.Builder
	out.Grow(len(s))
	var buf [4]byte
	for _, r := range s {
		if isASCIIAlnum(r) || strings.ContainsRune(keep, r) {
			out.WriteRune(r)
			continue
		}
		n := utf8.EncodeRune(buf[:], r)
		for _, b := range buf[:n] {
			out.WriteByte('%')
			out.WriteByte(hexDigits[b>>4])
			out.WriteByte(hexDigits[b&0x0F])
		}
	}
	return out.String(), true
}

func hexVal(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	default:
		return 0, false
	}
}

func parseHexByte(s string, i int) (byte, bool) {
	// Verify '%' prefix and two valid hexadecimal digits.
	if i+2 >= len(s) || s[i] != '%' {
		return 0, false
	}
	hi, ok1 := hexVal(s[i+1])
	lo, ok2 := hexVal(s[i+2])
	if !ok1 || !ok2 {
		return 0, false
	}
	return hi<<4 | lo, true
}

func decode(s string, reserved string) (string, bool) {
	// Walk input bytes, decoding %XX escapes and validating multi-byte UTF-8 sequences.
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] != '%' {
			out = append(out, s[i])
			i++
			continue
		}
		lead, ok := parseHexByte(s, i)
		if !ok {
			return "", false
		}
		if lead < 0x80 {
			if strings.IndexByte(reserved, lead) >= 0 {
				out = append(out, s[i:i+3]...)
			} else {
				out = append(out, lead)
			}
			i += 3
			continue
		}

		// Determine expected UTF-8 sequence length from the leading byte.
		var need int
		switch {
		case lead >= 0xC0 && lead <= 0xDF:
			need = 2
		case lead >= 0xE0 && lead <= 0xEF:
			need = 3
		case lead >= 0xF0 && lead <= 0xF7:
			need = 4
		default:
			return "", false
		}

		// Decode and validate continuation bytes for the multi-byte sequence.
		var seq [4]byte
		seq[0] = lead
		j := i + 3
		for k := 1; k < need; k++ {
			c, ok := parseHexByte(s, j)
			if !ok || c&0xC0 != 0x80 {
				return "", false
			}
			seq[k] = c
			j += 3
		}

		// Reject overlong encodings, UTF-16 surrogates, and out-of-range code points
		// while preserving valid U+FFFD (%EF%BF%BD).
		if !utf8.Valid(seq[:need]) {
			return "", false
		}
		r, size := utf8.DecodeRune(seq[:need])
		if size != need {
			return "", false
		}
		out = append(out, seq[:need]...)
		if r == vm.LoneSurrogateMark {
			out = append(out, seq[:need]...)
		}
		i = j
	}
	if !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

func runURI(m *vm.VM, args []vm.Value, name string, fn func(string) (string, bool)) (vm.Value, error) {
	// Coerce the first argument to string and invoke the codec.
	s, err := m.ToString(vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}
	out, ok := fn(s)
	if ok {
		return m.StrVal(out), nil
	}

	// Format standard URIError diagnostic matching encode vs decode context.
	why := "URI error"
	if strings.HasPrefix(name, "encode") {
		why = "String contained an illegal UTF-16 sequence."
	}
	return vm.Undef(), m.ThrowURIError(fmt.Sprintf("%s received malformed URI data: %s", name, why))
}

func encodeURIFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "encodeURI", EncodeURI)
}

func encodeURIComponentFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "encodeURIComponent", EncodeURIComponent)
}

func decodeURIFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "decodeURI", DecodeURI)
}

func decodeURIComponentFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "decodeURIComponent", DecodeURIComponent)
}
