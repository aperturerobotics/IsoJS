package json

import (
	"math"
	"math/rand/v2"
	"strconv"
	"testing"
	"unsafe"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// TestParserInternKeys checks that the per-position key cache returns the
// atom the table would, for the empty key, repeated keys and keys that move
// between positions, and that a new key's atom owns its text rather than
// slicing the input.
func TestParserInternKeys(t *testing.T) {
	v := jsvm.NewDefault()
	text := `{"zqxkey":1}`
	p := &parser{v: v, text: text}

	// A key sliced from the input interns to text in its own memory.
	key := text[2:8]
	a := p.intern(key, 0)
	if got := v.Atoms.Text(a); got != "zqxkey" || unsafe.StringData(got) == unsafe.StringData(key) {
		t.Fatalf("atom text %q aliases the input", got)
	}

	// Each lookup matches the table, whatever the cache held at that position.
	seq := []struct {
		key string
		pos int
	}{
		{"", 0}, {"alpha", 1}, {"", 0}, {"alpha", 0}, {"", 1}, {"beta", 1},
		{"beta", 1}, {"zqxkey", 0}, {"alpha", 20}, {"", 20},
	}
	for _, s := range seq {
		if got, want := p.intern(s.key, s.pos), v.Atoms.Intern(s.key); got != want {
			t.Fatalf("intern(%q, %d) = %d, want %d", s.key, s.pos, got, want)
		}
	}
}

// TestShortDecimal checks that digits and shortDecimal return ParseFloat's exact bits
// for every number it accepts, across integer and fraction splits of up to
// 15 digits with the largest values, and that it refuses 16 digits.
func TestShortDecimal(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	check := func(whole, frac string) {
		p := &parser{text: whole + frac}
		n, m := p.digits(0)
		k := 0
		if frac != "" {
			p.i++
			k, m = p.digits(m)
		}
		got, ok := shortDecimal(m, n, k)
		if !ok {
			t.Fatalf("%s%s refused", whole, frac)
		}
		want, err := strconv.ParseFloat(whole+frac, 64)
		if err != nil || math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("%s%s: got %v, want %v", whole, frac, got, want)
		}
	}
	digits := func(n int, lead bool) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('0' + r.IntN(10))
		}
		if lead && n > 1 && b[0] == '0' {
			b[0] = '1'
		}
		return string(b)
	}
	for total := 1; total <= 15; total++ {
		for k := 0; k < total; k++ {
			check("9"+digits(total-k-1, false), "")
			check(digits(total-k, true), "."+digits(k, false))
			check(digits(total-k, true), "."+"999999999999999"[:k])
			for range 2000 {
				frac := ""
				if k > 0 {
					frac = "." + digits(k, false)
				}
				check(digits(total-k, true), frac)
			}
		}
	}
	if _, ok := shortDecimal(1234567890123456, 16, 0); ok {
		t.Fatal("16 digits accepted")
	}
	if _, ok := shortDecimal(1234567890123456, 1, 15); ok {
		t.Fatal("16 digits with a fraction accepted")
	}
}
