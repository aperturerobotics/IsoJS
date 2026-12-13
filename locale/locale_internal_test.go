package locale

import "testing"

func TestASCIIClassifiers(t *testing.T) {
	// Boundary bytes around each ASCII range, plus empty and non-ASCII input.
	cases := []struct {
		in           string
		alpha, digit bool
		alnum        bool
	}{
		{"", false, false, false},
		{"a", true, false, true},
		{"z", true, false, true},
		{"A", true, false, true},
		{"Z", true, false, true},
		{"aZ", true, false, true},
		{"0", false, true, true},
		{"9", false, true, true},
		{"0123456789", false, true, true},
		{"a1", false, false, true},
		{"1a", false, false, true},
		{"@", false, false, false},
		{"[", false, false, false},
		{"`", false, false, false},
		{"{", false, false, false},
		{"/", false, false, false},
		{":", false, false, false},
		{"ab-", false, false, false},
		{"12 ", false, false, false},
		{"é", false, false, false},
		{"١", false, false, false},
		{"\x00", false, false, false},
	}
	for _, tc := range cases {
		if got := isASCIIAlpha(tc.in); got != tc.alpha {
			t.Errorf("isASCIIAlpha(%q) = %v, want %v", tc.in, got, tc.alpha)
		}
		if got := isASCIIDigit(tc.in); got != tc.digit {
			t.Errorf("isASCIIDigit(%q) = %v, want %v", tc.in, got, tc.digit)
		}
		if got := isASCIIAlnum(tc.in); got != tc.alnum {
			t.Errorf("isASCIIAlnum(%q) = %v, want %v", tc.in, got, tc.alnum)
		}
	}
}

func TestRegionVariantAndTitle(t *testing.T) {
	regions := map[string]bool{"US": true, "us": true, "419": true, "U": false, "USA": false, "41": false, "4190": false, "1A": false, "A1B": false}
	for in, want := range regions {
		if got := isValidRegion(in); got != want {
			t.Errorf("isValidRegion(%q) = %v, want %v", in, got, want)
		}
	}
	variants := map[string]bool{"1996": true, "fonipa": true, "abcde": true, "abcdefgh": true, "abcd": false, "199": false, "abcdefghi": false, "ab-cd": false, "": false}
	for in, want := range variants {
		if got := isValidVariant(in); got != want {
			t.Errorf("isValidVariant(%q) = %v, want %v", in, got, want)
		}
	}
	titles := map[string]string{"latn": "Latn", "LATN": "Latn", "hAnS": "Hans", "": "", "1abc": "1abc"}
	for in, want := range titles {
		if got := toTitleASCII(in); got != want {
			t.Errorf("toTitleASCII(%q) = %q, want %q", in, got, want)
		}
	}
}
