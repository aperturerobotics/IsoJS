package locale_test

import (
	"errors"
	"testing"

	"github.com/aperturerobotics/isojs/locale"
)

func TestParseAndCanonicalizeValid(t *testing.T) {
	// Verify BCP-47 parsing and canonical casing across tag forms.
	cases := []struct {
		input  string
		want   string
		lang   string
		script string
		region string
	}{
		{input: "en", want: "en", lang: "en"},
		{input: "EN-us", want: "en-US", lang: "en", region: "US"},
		{input: "zh-hans-cn", want: "zh-Hans-CN", lang: "zh", script: "Hans", region: "CN"},
		{input: "es-419", want: "es-419", lang: "es", region: "419"},
		{input: "sr-LATN-rs", want: "sr-Latn-RS", lang: "sr", script: "Latn", region: "RS"},
		{input: "de-DE-1996-fonipa", want: "de-DE-1996-fonipa", lang: "de", region: "DE"},
		{input: "de-DE-fonipa-1996", want: "de-DE-1996-fonipa", lang: "de", region: "DE"},
		{input: "  fr-CA  ", want: "fr-CA", lang: "fr", region: "CA"},
	}

	for _, tc := range cases {
		tag, err := locale.Parse(tc.input)
		if err != nil {
			t.Fatalf("Parse(%q) unexpected error: %v", tc.input, err)
		}
		if tag.Language != tc.lang || tag.Script != tc.script || tag.Region != tc.region {
			t.Errorf("Parse(%q) = %+v, want lang=%q script=%q region=%q", tc.input, tag, tc.lang, tc.script, tc.region)
		}
		if got := tag.String(); got != tc.want {
			t.Errorf("Parse(%q).String() = %q, want %q", tc.input, got, tc.want)
		}
		canon, err := locale.Canonicalize(tc.input)
		if err != nil || canon != tc.want {
			t.Errorf("Canonicalize(%q) = (%q, %v), want (%q, nil)", tc.input, canon, err, tc.want)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	// Verify malformed BCP-47 tags return ErrInvalidTag.
	invalid := []string{
		"",
		"   ",
		"e",
		"engl",
		"12",
		"en-",
		"en--US",
		"en-US-US",
		"en-US-abcd",
		"en-US-123456789",
		"en-US-1996-1996",
		"en_US",
		"en-US-foo!",
	}

	for _, input := range invalid {
		if _, err := locale.Parse(input); !errors.Is(err, locale.ErrInvalidTag) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalidTag", input, err)
		}
		if _, err := locale.Canonicalize(input); !errors.Is(err, locale.ErrInvalidTag) {
			t.Errorf("Canonicalize(%q) err = %v, want ErrInvalidTag", input, err)
		}
	}
}

func TestCompareStrings(t *testing.T) {
	// Verify case-insensitive primary order and deterministic tie-breaking.
	tag, err := locale.Parse("en-US")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	if cmp := locale.CompareStrings("apple", "Banana", tag); cmp >= 0 {
		t.Errorf("CompareStrings(apple, Banana) = %d, want < 0", cmp)
	}
	if cmp := locale.CompareStrings("Banana", "apple", tag); cmp <= 0 {
		t.Errorf("CompareStrings(Banana, apple) = %d, want > 0", cmp)
	}
	if cmp := locale.CompareStrings("same", "same", tag); cmp != 0 {
		t.Errorf("CompareStrings(same, same) = %d, want 0", cmp)
	}
	if cmp := locale.CompareStrings("Alpha", "alpha", tag); cmp >= 0 {
		t.Errorf("CompareStrings(Alpha, alpha) = %d, want < 0", cmp)
	}
}

func TestParseSubtagEdges(t *testing.T) {
	// Exercise ASCII letter/digit boundaries through the public parser.
	valid := map[string]string{
		"AZ":           "az",
		"zza":          "zza",
		"en-001":       "en-001",
		"en-Zzzz":      "en-Zzzz",
		"en-aa":        "en-AA",
		"en-ZZ-0abc":   "en-ZZ-0abc",
		"en-a1b2c":     "en-a1b2c",
		"en-Latn-9999": "en-Latn-9999",
		"en-Latn":      "en-Latn",
		"en-abcdefgh":  "en-abcdefgh",
	}
	for in, want := range valid {
		if got, err := locale.Canonicalize(in); err != nil || got != want {
			t.Errorf("Canonicalize(%q) = (%q, %v), want %q", in, got, err, want)
		}
	}
	invalid := []string{"e@", "e[", "e`", "e{", "1n", "é", "en-4@9", "en-12", "en-:::", "en-/00", "en-U$"}
	for _, in := range invalid {
		if _, err := locale.Parse(in); !errors.Is(err, locale.ErrInvalidTag) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalidTag", in, err)
		}
	}
	// A 3-digit subtag after a 4-letter script is a region, but four digits is a variant.
	tag, err := locale.Parse("sr-Cyrl-999")
	if err != nil || tag.Script != "Cyrl" || tag.Region != "999" || len(tag.Variants) != 0 {
		t.Fatalf("Parse(sr-Cyrl-999) = (%+v, %v)", tag, err)
	}
	tag, err = locale.Parse("sr-1999")
	if err != nil || tag.Region != "" || len(tag.Variants) != 1 || tag.Variants[0] != "1999" {
		t.Fatalf("Parse(sr-1999) = (%+v, %v)", tag, err)
	}
}

func TestTagStringAndCompareStringsEdges(t *testing.T) {
	if got := (locale.Tag{}).String(); got != "" {
		t.Errorf("zero Tag String = %q", got)
	}
	if got := (locale.Tag{Region: "US", Variants: []string{"x1234"}}).String(); got != "US-x1234" {
		t.Errorf("partial Tag String = %q", got)
	}
	var tag locale.Tag
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"", "a", -1},
		{"a", "", 1},
		{"abc", "ABD", -1},
		{"alpha", "Alpha", 1},
		{"ÉCOLE", "école", -1},
		{"b", "A", 1},
	}
	for _, tc := range cases {
		if got := locale.CompareStrings(tc.a, tc.b, tag); got != tc.want {
			t.Errorf("CompareStrings(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
