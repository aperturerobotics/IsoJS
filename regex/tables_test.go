package regex

import (
	"testing"

	"github.com/aperturerobotics/isojs/internal/table"
)

// TestTablesSorted checks that every keyed table is sorted with no repeated
// key, as table.Find requires.
func TestTablesSorted(t *testing.T) {
	for name, ok := range map[string]bool{
		"scriptAliases":    table.Sorted(scriptAliases),
		"binaryAliases":    table.Sorted(binaryAliases),
		"binaryProperties": table.Sorted(binaryProperties),
		"scriptExtensions": table.Sorted(scriptExtensions),
		"stringProperties": table.Sorted(stringProperties),
	} {
		if !ok {
			t.Errorf("%s is not sorted by key", name)
		}
	}
}
