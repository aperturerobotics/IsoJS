package strbuiltin

import (
	"slices"
	"strings"
)

// ---------- shared plumbing ----------

// clampIndex clamps the integer x into [0, limit] and returns it as an int.
func clampIndex(x float64, limit int) int {
	// Compare rather than call math.Max and math.Min, which Go does not
	// inline on amd64; x is an integer or infinity, never NaN, as
	// ToIntegerOrInfinity returns.
	switch {
	case x <= 0:
		return 0
	case x >= float64(limit):
		return limit
	}
	return int(x)
}

// ---------- constructor and static methods ----------

// codeUnitMask keeps the low 16 bits of a ToUint32 result.
const codeUnitMask = 0xFFFF

// ---------- character access ----------

// unitAt returns the code unit of s at the integer position i, if it is in range.
func unitAt(s string, i float64) (uint16, bool) {
	if i < 0 || i >= float64(len(s))+1 {
		return 0, false
	}
	return codeUnitAt(s, int(i))
}

// ---------- searching ----------

// indexUnits returns the first index at or after from where n occurs in h, or -1.
func indexUnits(h, n []uint16, from int) int {
	nLen := len(n)
	if nLen == 0 {
		if from <= len(h) {
			return from
		}
		return -1
	}
	last := len(h) - nLen
	if from > last {
		return -1
	}
	n0 := n[0]
	if nLen == 1 {
		for i := from; i <= last; i++ {
			if h[i] == n0 {
				return i
			}
		}
		return -1
	}
	rest := n[1:]
	for i := from; i <= last; i++ {
		if h[i] == n0 && slices.Equal(h[i+1:i+nLen], rest) {
			return i
		}
	}
	return -1
}

// ---------- extraction ----------

// ---------- case, whitespace, and padding ----------

// ---------- split ----------

// splitUnits splits h at each occurrence of the non-empty n, keeping at most limit pieces.
func splitUnits(h, n []uint16, limit int) []string {
	// Scan for the separator, cutting a piece at each occurrence until there are
	// limit pieces, and keep the rest as the last piece when there is room.
	var pieces []string
	nLen := len(n)
	n0 := n[0]
	rest := n[1:]
	last := len(h) - nLen
	start, i := 0, 0
	for len(pieces) < limit && i <= last {
		if h[i] == n0 && slices.Equal(h[i+1:i+nLen], rest) {
			pieces = append(pieces, fromUnits(h[start:i]))
			i += nLen
			start = i
		} else {
			i++
		}
	}
	if len(pieces) < limit {
		pieces = append(pieces, fromUnits(h[start:]))
	}
	return pieces
}

// ---------- replace ----------

// matchPositions returns where needle occurs in subject without overlap: the first only, or every one. An empty
// needle occurs at the start, or (for all) between every pair of code units and at both ends.
func matchPositions(subject, needle []uint16, all bool) []int {
	if len(needle) == 0 {
		if !all {
			return []int{0}
		}
		positions := make([]int, len(subject)+1)
		for i := range positions {
			positions[i] = i
		}
		return positions
	}
	var positions []int
	for i := indexUnits(subject, needle, 0); i >= 0; i = indexUnits(subject, needle, i+len(needle)) {
		positions = append(positions, i)
		if !all {
			break
		}
	}
	return positions
}

// expandReplacement appends template to out with the substitutions a string pattern admits: $$, $&, $`, and $'.
func expandReplacement(out, template, matched []uint16, pos int, subject []uint16) []uint16 {
	for i := 0; i < len(template); i++ {
		c := template[i]
		if c != '$' || i+1 >= len(template) {
			out = append(out, c)
			continue
		}
		switch template[i+1] {
		case '$':
			out = append(out, '$')
		case '&':
			out = append(out, matched...)
		case '`':
			out = append(out, subject[:pos]...)
		case '\'':
			out = append(out, subject[pos+len(matched):]...)
		default:
			out = append(out, c)
			continue
		}
		i++
	}
	return out
}

// replaceResult is how replaceText ended.
type replaceResult uint8

const (
	// replaceDone means the result holds the spliced text.
	replaceDone replaceResult = iota
	// replaceNone means pat did not match, so s is the result.
	replaceNone
	// replaceTooLong means the result passed limit while it was built.
	replaceTooLong
)

// appendReplaceText appends to dst the splice of template into the ASCII
// subject s at pat's first match, or every match when all is set, and
// returns dst unchanged when pat does not match or the result is too long. With s and template ASCII, a code
// unit offset is a byte offset and no surrogate pairs across a join, so the
// texts splice as bytes; a pattern with any non-ASCII text never matches. An
// empty pattern matches at the start, or (for all) at every offset
// including the end. Building stops once the result, with dst's bytes,
// passes limit units after a template.
func appendReplaceText(dst []byte, s, pat, template string, all bool, limit int) ([]byte, replaceResult) {
	// Find the first match; with none, s is the result.
	pos := index(s, pat)
	if pos < 0 {
		return dst, replaceNone
	}

	// Every match of one byte replaced by one literal byte keeps each
	// offset, so the result is s with those bytes swapped, and it passes
	// limit only if s with dst's bytes does.
	literal := strings.IndexByte(template, '$') < 0
	if all && literal && len(pat) == 1 && len(template) == 1 && len(dst)+len(s) <= limit {
		out := append(dst, s...)
		from, to := pat[0], template[0]
		for i := len(dst) + pos; i < len(out); i++ {
			if out[i] == from {
				out[i] = to
			}
		}
		return out, replaceDone
	}

	// Copy each gap and expanded template into dst, resuming after each
	// match; an empty pattern resumes one byte on. A template without $ is
	// appended whole.
	out := slices.Grow(dst, len(s)+len(template))
	last := 0
	for pos >= 0 {
		out = append(out, s[last:pos]...)
		if literal {
			out = append(out, template...)
		} else {
			out = expandText(out, template, s, pos, len(pat))
		}
		if len(out) > limit {
			return dst, replaceTooLong
		}
		last = pos + len(pat)
		next := last + max(0, 1-len(pat))
		if !all || next > len(s) {
			break
		}
		if pos = index(s[next:], pat); pos >= 0 {
			pos += next
		}
	}

	// As the unit path, the cap applies after each template, not the tail.
	return append(out, s[last:]...), replaceDone
}

// index is strings.Index calling IndexByte directly for a one-byte pattern,
// the common replace of a separator.
func index(s, pat string) int {
	if len(pat) == 1 {
		return strings.IndexByte(s, pat[0])
	}
	return strings.Index(s, pat)
}

// expandText is expandReplacement over ASCII text: template appended to out
// with $$, $& (the n bytes at pos), $` and $' replaced.
func expandText(out []byte, template, subject string, pos, n int) []byte {
	for i := 0; i < len(template); i++ {
		c := template[i]
		if c != '$' || i+1 >= len(template) {
			out = append(out, c)
			continue
		}
		switch template[i+1] {
		case '$':
			out = append(out, '$')
		case '&':
			out = append(out, subject[pos:pos+n]...)
		case '`':
			out = append(out, subject[:pos]...)
		case '\'':
			out = append(out, subject[pos+n:]...)
		default:
			out = append(out, c)
			continue
		}
		i++
	}
	return out
}

// ---------- concatenation and conversion ----------

// ---------- pattern methods ----------

// ---------- Unicode ----------
