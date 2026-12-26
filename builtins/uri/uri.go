package uri

import (
	"slices"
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

// asciiSet is a set of ASCII bytes as a 128 bit map.
type asciiSet [2]uint64

// newASCIISet returns the set of the ASCII alphanumerics and the bytes of
// extra.
func newASCIISet(extra string) asciiSet {
	// Add the alphanumerics, then each extra byte.
	var set asciiSet
	for c := byte(0); c < 0x80; c++ {
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			set.add(c)
		}
	}
	for i := 0; i < len(extra); i++ {
		set.add(extra[i])
	}
	return set
}

// add puts ASCII byte c in the set.
func (s *asciiSet) add(c byte) { s[c>>6] |= 1 << (c & 63) }

// has reports whether c is in the set; no byte of 0x80 or above is.
func (s *asciiSet) has(c byte) bool { return c < 0x80 && s[c>>6]&(1<<(c&63)) != 0 }

var (
	// uriKeep is what encodeURI leaves as is; componentKeep, encodeURIComponent.
	uriKeep       = newASCIISet(uriReserved + uriMarks + "#")
	componentKeep = newASCIISet(uriMarks)

	// uriKept is the set of escapes decodeURI leaves encoded; decodeURIComponent
	// decodes every escape. Neither holds an alphanumeric, which newASCIISet
	// adds, so they are built from the bytes alone.
	uriKept       = byteSet(uriReserved + "#")
	componentKept asciiSet
)

// byteSet returns the set of exactly the bytes of s.
func byteSet(s string) asciiSet {
	var set asciiSet
	for i := 0; i < len(s); i++ {
		set.add(s[i])
	}
	return set
}

// EncodeURI percent-encodes s as a full URI, preserving reserved characters, marks, and '#'.
func EncodeURI(s string) (string, bool) {
	return codecString(s, &uriKeep, encodeTo)
}

// EncodeURIComponent percent-encodes s as a URI component, preserving only unescaped marks.
func EncodeURIComponent(s string) (string, bool) {
	return codecString(s, &componentKeep, encodeTo)
}

// DecodeURI decodes percent-encoded UTF-8 sequences in s, leaving reserved escapes intact.
func DecodeURI(s string) (string, bool) {
	return codecString(s, &uriKept, decodeTo)
}

// DecodeURIComponent decodes all percent-encoded UTF-8 sequences in s.
func DecodeURIComponent(s string) (string, bool) {
	return codecString(s, &componentKept, decodeTo)
}

// codec is encodeTo or decodeTo: it appends s, transformed with set, to dst,
// or reports that s is unchanged by returning same, or fails with ok false.
type codec func(dst []byte, s string, set *asciiSet) (out []byte, same, ok bool)

// codecString runs fn on s and returns the result as a Go string.
func codecString(s string, set *asciiSet, fn codec) (string, bool) {
	var stack [128]byte
	out, same, ok := fn(stack[:0], s, set)
	switch {
	case !ok:
		return "", false
	case same:
		return s, true
	}
	return string(out), true
}

// encodeTo percent-encodes the UTF-8 form of s, keeping the ASCII bytes of
// keep, and appends it to dst. Text that is all kept bytes is reported
// same without being copied.
func encodeTo(dst []byte, s string, keep *asciiSet) ([]byte, bool, bool) {
	// Decode lone-surrogate-marked strings strictly; lone surrogates have no UTF-8 form.
	if vm.HasMark(s) {
		decoded, ok := vm.DecodeUTF16Strict(vm.UnitsOf(s))
		if !ok {
			return nil, false, false
		}
		s = decoded
	}

	// Skip the kept prefix; text kept whole is the result itself.
	i := 0
	for i < len(s) && keep.has(s[i]) {
		i++
	}
	if i == len(s) {
		return nil, true, true
	}

	// Copy the prefix, then emit kept bytes as is and percent-encode the
	// rest. A non-ASCII rune is encoded from its UTF-8 bytes, and a byte
	// that starts no valid sequence as U+FFFD, as ranging over s decodes it.
	dst = slices.Grow(dst, len(s)+16)
	dst = append(dst, s[:i]...)
	for i < len(s) {
		c := s[i]
		if keep.has(c) {
			dst = append(dst, c)
			i++
			continue
		}
		seq, n := s[i:i+1], 1
		if c >= utf8.RuneSelf {
			var r rune
			r, n = utf8.DecodeRuneInString(s[i:])
			seq = s[i : i+n]
			if r == utf8.RuneError && n == 1 {
				seq = "\xEF\xBF\xBD"
			}
		}
		for j := 0; j < len(seq); j++ {
			dst = append(dst, '%', hexDigits[seq[j]>>4], hexDigits[seq[j]&0x0F])
		}
		i += n
	}
	return dst, false, true
}

var hexDecodeTable = func() [256]byte {
	var tbl [256]byte
	for i := range tbl {
		tbl[i] = 0xFF
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = c - '0'
	}
	for c := byte('A'); c <= 'F'; c++ {
		tbl[c] = c - 'A' + 10
	}
	for c := byte('a'); c <= 'f'; c++ {
		tbl[c] = c - 'a' + 10
	}
	return tbl
}()

func parseHexByte(s string, i int) (byte, bool) {
	// Verify '%' prefix and two valid hexadecimal digits.
	if i+2 >= len(s) || s[i] != '%' {
		return 0, false
	}
	hi := hexDecodeTable[s[i+1]]
	lo := hexDecodeTable[s[i+2]]
	if (hi | lo) >= 16 {
		return 0, false
	}
	return hi<<4 | lo, true
}

// decodeTo decodes the %XX escapes of s, leaving encoded the ASCII escapes
// whose byte is in kept, and appends the text to dst. Text without an
// escape is reported same without being copied.
func decodeTo(dst []byte, s string, kept *asciiSet) ([]byte, bool, bool) {
	// Valid text without a '%' decodes to itself.
	first := strings.IndexByte(s, '%')
	if first < 0 {
		return nil, true, utf8.ValidString(s)
	}

	// Walk input bytes, decoding %XX escapes and validating multi-byte UTF-8
	// sequences. raw notes a non-ASCII byte copied as is, which the final
	// check validates; every decoded sequence is validated where it is read.
	dst = slices.Grow(dst, len(s))
	dst = append(dst, s[:first]...)
	raw := !isASCII(s[:first])
	for i := first; i < len(s); {
		if s[i] != '%' {
			raw = raw || s[i] >= utf8.RuneSelf
			dst = append(dst, s[i])
			i++
			continue
		}
		lead, ok := parseHexByte(s, i)
		if !ok {
			return nil, false, false
		}
		if lead < 0x80 {
			if kept.has(lead) {
				dst = append(dst, s[i:i+3]...)
			} else {
				dst = append(dst, lead)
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
			return nil, false, false
		}

		// Decode and validate continuation bytes for the multi-byte sequence.
		var seq [4]byte
		seq[0] = lead
		j := i + 3
		for k := 1; k < need; k++ {
			c, ok := parseHexByte(s, j)
			if !ok || c&0xC0 != 0x80 {
				return nil, false, false
			}
			seq[k] = c
			j += 3
		}

		// Reject overlong encodings, UTF-16 surrogates, and out-of-range code
		// points, each of which decodes as one byte, while keeping a valid
		// U+FFFD (%EF%BF%BD), which decodes as three.
		r, size := utf8.DecodeRune(seq[:need])
		if size != need {
			return nil, false, false
		}
		dst = append(dst, seq[:need]...)
		if r == vm.LoneSurrogateMark {
			dst = append(dst, seq[:need]...)
		}
		i = j
	}
	if raw && !utf8.Valid(dst) {
		return nil, false, false
	}
	return dst, false, true
}

// isASCII reports whether s holds only ASCII bytes.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// runURI converts the first argument to a string and runs fn on it with
// set, building the result in a stack buffer. An unchanged string argument
// is returned as is; encoded text, all ASCII, is stored without a scan.
func runURI(m *vm.VM, args []vm.Value, name string, set *asciiSet, fn codec) (vm.Value, error) {
	// Coerce the first argument to string and invoke the codec.
	arg := vm.Arg(args, 0)
	s, err := m.ToString(arg)
	if err != nil {
		return vm.Undef(), err
	}
	var buf [128]byte
	out, same, ok := fn(buf[:0], s, set)
	switch {
	case ok && same && arg.Kind == vm.KindStr:
		return arg, nil
	case ok && same:
		return m.StrVal(s), nil
	case ok && name[0] == 'e':
		return m.ASCIIBytesVal(out), nil
	case ok:
		return m.BytesVal(out), nil
	}

	// Format standard URIError diagnostic matching encode vs decode context.
	why := "URI error"
	if strings.HasPrefix(name, "encode") {
		why = "String contained an illegal UTF-16 sequence."
	}
	return vm.Undef(), m.ThrowURIError(name + " received malformed URI data: " + why)
}

func encodeURIFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "encodeURI", &uriKeep, encodeTo)
}

func encodeURIComponentFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "encodeURIComponent", &componentKeep, encodeTo)
}

func decodeURIFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "decodeURI", &uriKept, decodeTo)
}

func decodeURIComponentFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return runURI(m, args, "decodeURIComponent", &componentKept, decodeTo)
}
