package cldr

import (
	"slices"
	"testing"

	"github.com/aperturerobotics/isojs/internal/table"
)

// TestTablesSorted checks that every keyed table is sorted with no repeated
// key, as table.Find requires.
func TestTablesSorted(t *testing.T) {
	for name, ok := range map[string]bool{
		"likelyScript":          table.Sorted(likelyScript),
		"likelyRegionScript":    table.Sorted(likelyRegionScript),
		"parents":               table.Sorted(parents),
		"decimalSymbolsIndex":   table.Sorted(decimalSymbolsIndex),
		"decimalDigits":         table.Sorted(decimalDigits),
		"regionCalendars":       table.Sorted(regionCalendars),
		"likelyCalendarRegions": table.Sorted(likelyCalendarRegions),
		"specialNonStarters":    table.Sorted(specialNonStarters),
		"caseFirstValues":       table.Sorted(caseFirstValues),
		"numericValues":         table.Sorted(numericValues),
		"collationTypes":        slices.IsSorted(collationTypes),
	} {
		if !ok {
			t.Errorf("%s is not sorted by key", name)
		}
	}
}
