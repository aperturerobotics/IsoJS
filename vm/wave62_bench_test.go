package vm

import (
	"strconv"
	"testing"
)

func parseFloatRef(s string) (float64, error) { return strconv.ParseFloat(s, 64) }

func BenchmarkCanonicalNumericNonNumeric(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	keys := []Atom{
		v.Atoms.Intern("length"),
		v.Atoms.Intern("byteLength"),
		v.Atoms.Intern("byteOffset"),
		v.Atoms.Intern("buffer"),
		v.Atoms.Intern("subarray"),
		v.Atoms.Intern("slice"),
		v.Atoms.Intern("foo"),
		v.Atoms.Intern("+1"),
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink bool
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sink = v.canonicalNumeric(k)
		}
	}
	_ = sink
}

func BenchmarkCanonicalNumericNumbers(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	keys := []Atom{
		v.Atoms.Intern("-0"),
		v.Atoms.Intern("-1"),
		v.Atoms.Intern("-42"),
		v.Atoms.Intern("0"),
		v.Atoms.Intern("12345"),
		v.Atoms.Intern("NaN"),
		v.Atoms.Intern("Infinity"),
		v.Atoms.Intern("-Infinity"),
	}
	b.ReportAllocs()
	b.ResetTimer()
	var sink bool
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sink = v.canonicalNumeric(k)
		}
	}
	_ = sink
}

func TestCanonicalNumericEquivalence(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	cases := []string{
		"", "0", "-0", "00", "-00", "01", "-01", "1", "-1", "42", "-42",
		"123456789012345", "-123456789012345",
		"9007199254740991", "9007199254740992", "9007199254740993",
		"-9007199254740991", "-9007199254740993",
		"1.5", "-1.5", "1.0", "0.5", ".5", "1.",
		"1e21", "1e+21", "1E+21", "1e-7", "1e-6", "0.000001", "1e20",
		"NaN", "-NaN", "NaN1", "Infinity", "-Infinity", "+Infinity", "Infinity2",
		"+1", "+0", " 1", "1 ", "-", "-a", "123abc", "length", "byteLength",
	}
	for _, s := range cases {
		k := v.Atoms.Intern(s)
		got := v.canonicalNumeric(k)
		want := s == "-0"
		if !want {
			if n, err := parseFloatRef(s); err == nil && formatJSNumber(n) == s {
				want = true
			}
		}
		if got != want {
			t.Fatalf("canonicalNumeric(%q) = %v, want %v", s, got, want)
		}
	}
}
