// Package regexp implements ECMAScript RegExp compilation, UTF-16 subject
// matching, and String regular-expression operations.
package regexp

import (
	"regexp"
	"unicode/utf16"
	"unicode/utf8"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// Subject prepares a string for ECMAScript code-unit indexing: ASCII text is
// indexed directly by byte offset, while non-ASCII text maintains UTF-16 code
// units and a byte-offset mapping for regexp matching.
type Subject struct {
	// Text is the text being searched.
	Text string
	// Units holds its UTF-16 code units, and is nil when the text is ASCII.
	Units []uint16
	// UnitToPos maps each UTF-16 code unit boundary to a byte offset in Text, and
	// is nil when the text is ASCII.
	UnitToPos []int
}

// NewSubject builds a Subject from an interned string in vm.
func NewSubject(vm *runtime.VM, s runtime.StrId) *Subject {
	return NewSubjectFromString(vm.StringText(s))
}

// NewSubjectFromString builds a Subject directly from a Go string.
func NewSubjectFromString(text string) *Subject {
	// Index ASCII text directly by byte offset.
	if runtime.IsASCII(text) {
		return &Subject{Text: text}
	}

	// Build UTF-16 code units alongside their corresponding UTF-8 byte offsets.
	units := make([]uint16, 0, len(text))
	pos := make([]int, 0, len(text)+1)
	for byteOff, r := range text {
		if r <= 0xFFFF {
			units = append(units, uint16(r))
			pos = append(pos, byteOff)
			continue
		}
		hi, lo := utf16.EncodeRune(r)
		units = append(units, uint16(hi), uint16(lo))
		pos = append(pos, byteOff, byteOff)
	}
	pos = append(pos, len(text))
	return &Subject{Text: text, Units: units, UnitToPos: pos}
}

// Len returns the length of the subject in UTF-16 code units.
func (s *Subject) Len() int {
	if s.Units != nil {
		return len(s.Units)
	}
	return len(s.Text)
}

// Slice returns the substring spanning UTF-16 code unit range [start, end).
func (s *Subject) Slice(start, end int) string {
	// Clamp the range to the subject and return an empty string when it is empty.
	n := s.Len()
	if start > n {
		start = n
	}
	if end > n {
		end = n
	}
	if start >= end {
		return ""
	}
	if s.Units == nil {
		return s.Text[start:end]
	}
	return string(utf16.Decode(s.Units[start:end]))
}

// Advance implements ECMAScript AdvanceStringIndex: advances by one code unit,
// or by two code units when unicode is true and index points to a surrogate pair.
func (s *Subject) Advance(index int, unicode bool) int {
	if unicode && s.Units != nil && index+1 < len(s.Units) {
		hi, lo := s.Units[index], s.Units[index+1]
		if hi >= 0xD800 && hi < 0xDC00 && lo >= 0xDC00 && lo < 0xE000 {
			return index + 2
		}
	}
	return index + 1
}

// byteOffset maps a UTF-16 code unit index to a UTF-8 byte offset in s.Text.
func (s *Subject) byteOffset(unitIdx int) int {
	if s.Units == nil {
		return unitIdx
	}
	if unitIdx <= 0 {
		return 0
	}
	if unitIdx >= len(s.UnitToPos) {
		return len(s.Text)
	}
	return s.UnitToPos[unitIdx]
}

// unitOffset maps a UTF-8 byte offset in s.Text to a UTF-16 code unit index.
func (s *Subject) unitOffset(byteOff int) int {
	if s.Units == nil {
		return byteOff
	}
	// Count UTF-16 code units in Text[:byteOff].
	units := 0
	for i := 0; i < byteOff && i < len(s.Text); {
		r, size := utf8.DecodeRuneInString(s.Text[i:])
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		i += size
	}
	return units
}

// Find locates the leftmost match of re in subject starting at or after UTF-16 offset start.
func Find(re *regexp.Regexp, _ bool, subject *Subject, start int) *Match {
	// Refuse a start outside the subject.
	if start < 0 || start > subject.Len() {
		return nil
	}

	// Execute regexp search on the UTF-8 suffix corresponding to start.
	baseByte := subject.byteOffset(start)
	loc := re.FindStringSubmatchIndex(subject.Text[baseByte:])
	if loc == nil {
		return nil
	}

	// Convert UTF-8 byte offsets back to UTF-16 code unit indices.
	mStart := subject.unitOffset(baseByte + loc[0])
	mEnd := subject.unitOffset(baseByte + loc[1])
	numCaps := len(loc)/2 - 1
	caps := make([]*MatchRange, numCaps)
	for i := 0; i < numCaps; i++ {
		cStart, cEnd := loc[2*(i+1)], loc[2*(i+1)+1]
		if cStart >= 0 && cEnd >= 0 {
			caps[i] = &MatchRange{
				Start: subject.unitOffset(baseByte + cStart),
				End:   subject.unitOffset(baseByte + cEnd),
			}
		}
	}

	// Take the group names without the entry for the whole match.
	names := re.SubexpNames()
	if len(names) > 1 {
		names = names[1:]
	} else {
		names = nil
	}
	return &Match{Start: mStart, End: mEnd, Captures: caps, GroupNames: names}
}
