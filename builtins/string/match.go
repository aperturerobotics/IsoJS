package strbuiltin

// Match represents one successful regular expression match.
type Match struct {
	Groups     []Range // Groups[0] is the full match; Groups[1..] are capture groups.
	NamedOrder []string
	NamedMap   map[string][]int // Supports duplicate named groups across alternatives.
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
