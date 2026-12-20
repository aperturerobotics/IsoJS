package regex

// Match represents one successful regular expression match.
type Match struct {
	// Groups holds the ranges of the full match at index 0 followed by the capture
	// groups.
	Groups []Range
	// NamedOrder lists the distinct capture group names in the order they appear
	// in the pattern.
	NamedOrder []string
	// NamedMap maps each group name to the indices of every group with that name,
	// since alternatives may reuse a name.
	NamedMap map[string][]int
	// NamedIdx holds, for each name in NamedOrder, the group indices that
	// carry it, as NamedMap does.
	NamedIdx [][]int
}

// Start returns the UTF-16 start offset of the full match.
func (m *Match) Start() int { return m.Groups[0].Start }

// End returns the UTF-16 end offset of the full match.
func (m *Match) End() int { return m.Groups[0].End }

// NamedAt returns the index of the first group that took part in the match
// among those carrying the k'th name of NamedOrder, or -1 when none did.
func (m *Match) NamedAt(k int) int {
	for _, idx := range m.NamedIdx[k] {
		if idx < len(m.Groups) && m.Groups[idx].Valid {
			return idx
		}
	}
	return -1
}

// NamedGroup returns the first matched range for a named capture group.
func (m *Match) NamedGroup(name string) Range {
	for _, idx := range m.NamedMap[name] {
		if idx < len(m.Groups) && m.Groups[idx].Valid {
			return m.Groups[idx]
		}
	}
	return Range{}
}
