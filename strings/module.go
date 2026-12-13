package strings

import (
	"fmt"
	"math"
	stdstrings "strings"
)

// StrTable provides read-only string and atom lookup shared between full
// Strings arenas and compact ModuleStrings tables.
type StrTable interface {
	// GetStr returns the text of string id.
	GetStr(id StrID) string
	// AtomText returns the text of the string that atom a interns.
	AtomText(a Atom) string
}

// GetStr implements StrTable for Strings.
func (s *Strings) GetStr(id StrID) string { return s.Get(id) }

// AtomText implements StrTable for Strings.
func (s *Strings) AtomText(a Atom) string { return s.Text(a) }

// ModuleStrings is a compact immutable delta string/atom table layered over
// the shared base image.
type ModuleStrings struct {
	text    string
	ends    []uint32
	atomStr []StrID
}

// NewModuleStrings extracts the delta beyond BaseImage from a compiled Strings.
func NewModuleStrings(s *Strings) (*ModuleStrings, error) {
	// Compute delta ranges and concatenate only module-local strings.
	baseBufs, baseAtoms := baseImage.Counts()
	totalBufs, totalAtoms := s.Counts()
	deltaBufs := max(totalBufs-baseBufs, 0)
	deltaAtoms := max(totalAtoms-baseAtoms, 0)

	// Concatenate the delta strings into one text and record where each ends.
	var text stdstrings.Builder
	ends := make([]uint32, 0, deltaBufs)
	for i := baseBufs; i < totalBufs; i++ {
		text.WriteString(s.Get(StrID(i)))
		if text.Len() > math.MaxUint32 {
			return nil, fmt.Errorf("module string table exceeds uint32 bytes")
		}
		ends = append(ends, uint32(text.Len()))
	}

	// Collect the string backing each delta atom and build the compact table.
	atomStr := make([]StrID, 0, deltaAtoms)
	for a := baseAtoms; a < totalAtoms; a++ {
		atomStr = append(atomStr, s.AtomStr(Atom(a)))
	}
	return &ModuleStrings{
		text:    text.String(),
		ends:    ends,
		atomStr: atomStr,
	}, nil
}

// BaseImage returns the shared read-only base string table that module deltas
// are layered over. Callers must not mutate it.
func BaseImage() *Strings { return baseImage }

// ModuleStringsFromDelta constructs a ModuleStrings from pre-validated buffers.
func ModuleStringsFromDelta(text string, ends []uint32, atomStr []StrID) *ModuleStrings {
	return &ModuleStrings{
		text:    text,
		ends:    ends,
		atomStr: atomStr,
	}
}

// Counts returns total logical string and atom counts including the base image.
func (m *ModuleStrings) Counts() (bufs, atoms int) {
	baseBufs, baseAtoms := baseImage.Counts()
	return baseBufs + len(m.ends), baseAtoms + len(m.atomStr)
}

// DeltaText returns the concatenated delta string buffer.
func (m *ModuleStrings) DeltaText() string { return m.text }

// DeltaEnds returns the cumulative byte end offsets of delta strings.
func (m *ModuleStrings) DeltaEnds() []uint32 { return m.ends }

// DeltaAtomStr returns the StrID mapping of delta atoms.
func (m *ModuleStrings) DeltaAtomStr() []StrID { return m.atomStr }

// Get returns the string for id from either the base image or delta table.
func (m *ModuleStrings) Get(id StrID) string {
	// Resolve base image slots directly, otherwise slice the delta buffer.
	base := baseImage
	baseBufs := len(base.Bufs)
	idx := int(id)
	if idx < baseBufs {
		return base.Get(id)
	}

	// Slice the delta string out of the shared text using the recorded end
	// offsets.
	i := idx - baseBufs
	start := 0
	if i > 0 {
		start = int(m.ends[i-1])
	}
	end := int(m.ends[i])
	return m.text[start:end]
}

// AtomStr returns the StrID backing atom a.
func (m *ModuleStrings) AtomStr(a Atom) StrID {
	// Resolve a base atom from the base image, or look up a delta atom.
	base := baseImage
	baseAtoms := len(base.atomStr)
	idx := int(a)
	if idx < baseAtoms {
		return base.AtomStr(a)
	}
	return m.atomStr[idx-baseAtoms]
}

// Text returns the canonical text of atom a.
func (m *ModuleStrings) Text(a Atom) string {
	return m.Get(m.AtomStr(a))
}

// GetStr implements StrTable for ModuleStrings.
func (m *ModuleStrings) GetStr(id StrID) string { return m.Get(id) }

// AtomText implements StrTable for ModuleStrings.
func (m *ModuleStrings) AtomText(a Atom) string { return m.Text(a) }
