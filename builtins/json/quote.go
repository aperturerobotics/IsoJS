package json

import (
	"fmt"
	"slices"
	"sync"
	"unsafe"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// textBuf collects serialized text. A write that fits extends the slice by
// reslicing it in place, which stores only its length (an append into the
// field stores its pointer as well): strings.Builder
// assigns its buffer pointer on every write, a write barrier whenever the
// collector is marking, and the VM heap keeps it marking for much of a
// large serialization. Only growth stores the pointer. The zero textBuf is
// empty; String shares the bytes, so a caller that keeps the text past the
// next write or the release copies it.
type textBuf struct {
	b []byte
}

// doubleLimit is the capacity below which grow doubles the buffer. append
// grows a byte slice past 256 bytes by about a quarter, which copies a
// 100 KB text some twenty times over; doubling copies it about once. A
// buffer past the limit grows by the quarter steps again and leaves the
// pool when released.
const doubleLimit = 4 << 20

// textBufs keeps output buffers between JSON.stringify calls, so a call
// writes into the last call's storage and allocates its text once, at its
// exact size, where a fresh buffer doubling from empty allocates about
// twice the text. A result reads only the bytes its own call wrote, so the
// stale bytes past them never reach another call or Vm.
var textBufs = sync.Pool{New: func() any { return new(textBuf) }}

// release empties t, drops storage past doubleLimit so one huge result pins
// no memory, and returns t to textBufs.
func (t *textBuf) release() {
	t.b = t.b[:0]
	if cap(t.b) > doubleLimit {
		t.b = nil
	}
	textBufs.Put(t)
}

// grow makes room for n more bytes. It stays out of line, as the rare path,
// so the writers that call it inline into the walk.
//
//go:noinline
func (t *textBuf) grow(n int) {
	if c := cap(t.b); c < doubleLimit {
		n = max(n, c)
	}
	t.b = slices.Grow(t.b, n)
}

// WriteString appends s.
func (t *textBuf) WriteString(s string) {
	// Reslice over the room the check ensures, as writeQuoted does: a
	// reslice of the field into itself stores just the length. An append
	// would store the pointer too, paying the write barrier, since its grow
	// and copy paths join before the store.
	n := len(t.b)
	if cap(t.b)-n < len(s) {
		t.grow(len(s))
	}
	t.b = t.b[:n+len(s)]
	copy(t.b[n:], s)
}

// Write appends p; it never fails, and satisfies io.Writer for fmt.
func (t *textBuf) Write(p []byte) (int, error) {
	t.WriteString(unsafe.String(unsafe.SliceData(p), len(p)))
	return len(p), nil
}

// WriteByte appends c; it never fails. It fits the inline budget, so the
// walk's punctuation writes inline. A full buffer takes the out of line
// appendByte; with room, the append into the field it was read from
// compiles to the in place form, which stores only the length.
func (t *textBuf) WriteByte(c byte) error {
	if len(t.b) == cap(t.b) {
		return t.appendByte(c)
	}
	t.b = append(t.b, c)
	return nil
}

// appendByte grows a full buffer as grow does and appends c, WriteByte's
// rare path.
//
//go:noinline
func (t *textBuf) appendByte(c byte) error {
	t.grow(1)
	n := len(t.b)
	t.b = t.b[:n+1]
	t.b[n] = c
	return nil
}

// writeQuoted appends s between double quotes with one capacity check.
func (t *textBuf) writeQuoted(s string) {
	// Grow once for the text and both quotes, then fill them in place.
	n := len(t.b)
	if cap(t.b)-n < len(s)+2 {
		t.grow(len(s) + 2)
	}
	t.b = t.b[:n+len(s)+2]
	t.b[n] = '"'
	copy(t.b[n+1:], s)
	t.b[n+1+len(s)] = '"'
}

// Len returns the number of bytes written.
func (t *textBuf) Len() int { return len(t.b) }

// String returns the text written, sharing its bytes.
func (t *textBuf) String() string { return unsafe.String(unsafe.SliceData(t.b), len(t.b)) }

// writeNumber writes a number's JSON form: null when not finite, otherwise
// the JavaScript number text.
func writeNumber(sb *textBuf, x float64) {
	// x-x is zero exactly when x is finite; NaN and both infinities give NaN.
	if x-x != 0 {
		sb.WriteString("null")
		return
	}

	// Reserve the longest number text (25 bytes) and format in place, so
	// the digits are not copied from a scratch array. The text lands in the
	// reserved room, so reslicing the field over itself records it without
	// storing a pointer, which would pay the collector's write barrier.
	if cap(sb.b)-len(sb.b) < 32 {
		sb.grow(32)
	}
	out := jsvm.AppendNumber(sb.b, x)
	if unsafe.SliceData(out) == unsafe.SliceData(sb.b) {
		sb.b = sb.b[:len(out)]
		return
	}
	sb.b = out
}

// writeString appends s as a JSON string literal. A lone surrogate is
// written as a lowercase \uXXXX escape, as JSON.stringify requires; the rest
// of the text stays in VM encoding.
func writeString(sb *textBuf, s string) {
	// One pass finds the prefix that needs no escape and holds no mark lead
	// byte 0xF4; text that is all prefix, as keys and most values are, is
	// copied between its quotes at once.
	i := 0
	for i < len(s) {
		if c := s[i]; c < 0x20 || c == '"' || c == '\\' || c == 0xF4 {
			break
		}
		i++
	}
	if i == len(s) {
		sb.writeQuoted(s)
		return
	}

	// Text without surrogate marks needs only the ordinary escapes, from
	// the first byte that may need one.
	if !jsvm.HasMark(s[i:]) {
		sb.WriteByte('"')
		sb.WriteString(s[:i])
		writeText(sb, s[i:])
		sb.WriteByte('"')
		return
	}

	// Paired surrogates pass through; a lone one is escaped.
	sb.WriteByte('"')
	units := jsvm.UnitsOf(s)
	start := 0
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
			i++
			continue
		}
		if u < 0xD800 || u > 0xDFFF {
			continue
		}
		writeText(sb, jsvm.StringFromUnits(units[start:i]))
		fmt.Fprintf(sb, `\u%04x`, u)
		start = i + 1
	}
	writeText(sb, jsvm.StringFromUnits(units[start:]))
	sb.WriteByte('"')
}

// shortEscapes maps the characters JSON writes as two-character escapes.
var shortEscapes = map[byte]string{'"': `\"`, '\\': `\\`, '\b': `\b`, '\f': `\f`, '\n': `\n`, '\r': `\r`, '\t': `\t`}

// writeText appends s with JSON escapes for quotes, backslashes and control
// characters, without the surrounding quotes.
func writeText(sb *textBuf, s string) {
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		sb.WriteString(s[start:i])
		if e, ok := shortEscapes[c]; ok {
			sb.WriteString(e)
		} else {
			fmt.Fprintf(sb, `\u%04x`, c)
		}
		start = i + 1
	}
	sb.WriteString(s[start:])
}
