package json

import (
	"fmt"
	"math"
	"strings"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// writeNumber writes a number's JSON form: null when not finite, otherwise
// the JavaScript number text.
func writeNumber(sb *strings.Builder, x float64) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		sb.WriteString("null")
		return
	}
	var buf [32]byte
	sb.Write(jsvm.AppendNumber(buf[:0], x))
}

// writeString appends s as a JSON string literal. A lone surrogate is
// written as a lowercase \uXXXX escape, as JSON.stringify requires; the rest
// of the text stays in VM encoding.
func writeString(sb *strings.Builder, s string) {
	// Text without surrogate marks needs only the ordinary escapes.
	sb.WriteByte('"')
	if !jsvm.HasMark(s) {
		writeText(sb, s)
		sb.WriteByte('"')
		return
	}

	// Paired surrogates pass through; a lone one is escaped.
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
func writeText(sb *strings.Builder, s string) {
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
