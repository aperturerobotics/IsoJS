package vm

import "testing"

// TestOneCharStringsShareSlots makes one character strings through
// StringVal, as character reads, spreads and splits do, and checks that
// ASCII ones are CharStr's shared strings and take no table slot, so a
// loop over millions of characters stays under the live string limit.
func TestOneCharStringsShareSlots(t *testing.T) {
	v := NewDefault()
	before := v.Atoms.Len()
	for i := range 1000 {
		c := byte(i % 128)
		if got := v.StringVal(string(rune(c))); got != v.CharStr(uint16(c)) {
			t.Fatalf("%q: got slot %d, want the shared %d", c, got.Str(), v.CharStrs[c])
		}
	}
	if grew := v.Atoms.Len() - before; grew != 0 {
		t.Fatalf("one character ASCII strings took %d slots", grew)
	}
	if got := v.Atoms.Get(v.StringVal("é").Str()); got != "é" {
		t.Fatalf("other text reads %q", got)
	}
}
