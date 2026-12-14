package strbuiltin

import (
	"math"
	"slices"
	"strings"
)

// ---------- shared plumbing ----------

// clampIndex clamps the integer x into [0, limit] and returns it as an int.
func clampIndex(x float64, limit int) int {
	return int(math.Max(0, math.Min(x, float64(limit))))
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

// find16 returns the first code unit index at or after from where needle occurs in hay, or -1.
func find16(hay, needle string, from int) int {
	if isASCII(hay) && isASCII(needle) {
		if from > len(hay) {
			return -1
		}
		if i := strings.Index(hay[from:], needle); i >= 0 {
			return from + i
		}
		return -1
	}
	return indexUnits(units(hay), units(needle), from)
}

// indexUnits returns the first index at or after from where n occurs in h, or -1.
func indexUnits(h, n []uint16, from int) int {
	for i := from; i+len(n) <= len(h); i++ {
		if slices.Equal(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

// rfind16 returns the last code unit index at or before from where needle occurs in hay, or -1.
func rfind16(hay, needle string, from int) int {
	// A negative start finds nothing; ASCII text searches bytes, and other text
	// compares code units backward from the start.
	if from < 0 {
		return -1
	}
	if isASCII(hay) && isASCII(needle) {
		if len(needle) > len(hay) {
			return -1
		}
		limit := min(from, len(hay)-len(needle)) + len(needle)
		return strings.LastIndex(hay[:limit], needle)
	}
	h, n := units(hay), units(needle)
	if len(n) > len(h) {
		return -1
	}
	for i := min(from, len(h)-len(n)); i >= 0; i-- {
		if slices.Equal(h[i:i+len(n)], n) {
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
	start, i := 0, 0
	for len(pieces) < limit && i+len(n) <= len(h) {
		if slices.Equal(h[i:i+len(n)], n) {
			pieces = append(pieces, fromUnits(h[start:i]))
			i += len(n)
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

// ---------- concatenation and conversion ----------

// ---------- pattern methods ----------

// ---------- Unicode ----------
