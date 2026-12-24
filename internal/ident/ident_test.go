package ident

import "testing"

// TestIdent checks the characters whose class a test of letters and digits
// alone gets wrong.
func TestIdent(t *testing.T) {
	for _, c := range []struct {
		r           rune
		start, part bool
	}{
		{'a', true, true}, {'$', true, true}, {'_', true, true}, {'7', false, true}, {'-', false, false},
		{'é', true, true}, {'\u2118', true, true}, {'\u212E', true, true}, {'\u309B', true, true}, {'\u2160', true, true},
		{'\u00B7', false, true}, {'\u1369', false, true}, {'\u19DA', false, true}, {'\u0300', false, true}, {'\u203F', false, true},
		{'\u200C', false, true}, {'\u200D', false, true}, {'\u0660', false, true},
		{'\u2E2F', false, false}, {'\u20DD', false, false}, {'\u00B2', false, false}, {'\u2028', false, false}, {'😀', false, false},
	} {
		if Start(c.r) != c.start || Part(c.r) != c.part {
			t.Errorf("%U: got start %v part %v, want %v %v", c.r, Start(c.r), Part(c.r), c.start, c.part)
		}
	}
}
