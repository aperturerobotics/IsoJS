package vm

import (
	"strings"
	"testing"
)

// TestFrameLabelPlainNames checks the ASCII shortcut against names that must
// take the general path: a line break, a 201 unit name, and non-ASCII text
// cut by UTF-16 units.
func TestFrameLabelPlainNames(t *testing.T) {
	long := strings.Repeat("a", maxFrameNameUnits)
	for _, c := range []struct{ name, want string }{
		{"f", "f"},
		{long, long},
		{long + "b", long},
		{"a\nb\rc", "a b c"},
		{"a b", "a b"},
		{"é" + long, "é" + long[:maxFrameNameUnits-1]},
		{"", ""},
	} {
		if got := frameLabel(c.name); got != c.want {
			t.Fatalf("frameLabel(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}
