package json

import (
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
