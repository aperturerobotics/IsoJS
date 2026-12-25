package strings

// ModuleStrings is a compact immutable delta string/atom table layered over
// the shared base image.
type ModuleStrings struct {
	text    string
	ends    []uint32
	atomStr []StrID
}

// BaseImage returns the shared read-only base string table that module deltas
// are layered over. Callers must not mutate it.
func BaseImage() Base { return baseImage }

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
	baseBufs := len(baseImage)
	idx := int(id)
	if idx < baseBufs {
		return baseImage[idx]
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
	baseAtoms := len(baseImage)
	idx := int(a)
	if idx < baseAtoms {
		return StrID(a)
	}
	return m.atomStr[idx-baseAtoms]
}

// Text returns the canonical text of atom a.
func (m *ModuleStrings) Text(a Atom) string {
	return m.Get(m.AtomStr(a))
}
