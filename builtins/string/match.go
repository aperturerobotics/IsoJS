package strbuiltin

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
}

// Start returns the UTF-16 start offset of the full match.
func (m *Match) Start() int { return m.Groups[0].Start }

// End returns the UTF-16 end offset of the full match.
func (m *Match) End() int { return m.Groups[0].End }

// NamedGroup returns the first matched range for a named capture group.
func (m *Match) NamedGroup(name string) Range {
	for _, idx := range m.NamedMap[name] {
		if idx < len(m.Groups) && m.Groups[idx].Valid {
			return m.Groups[idx]
		}
	}
	return Range{}
}
