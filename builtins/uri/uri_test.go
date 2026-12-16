package uri

import (
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func TestEncodeAndDecodeURI(t *testing.T) {
	// Verify encodeURI preserves reserved URI syntax while encoding spaces and Unicode.
	m := vm.NewDefault()
	Setup(m)

	got, err := m.Invoke(m.GetGlobal("encodeURI"), vm.Undef(), []vm.Value{
		m.StrVal("https://example.com/a b?c=1&d=é#frag"),
	})
	if err != nil {
		t.Fatalf("encodeURI failed: %v", err)
	}
	want := "https://example.com/a%20b?c=1&d=%C3%A9#frag"
	if m.Text(got.Str()) != want {
		t.Fatalf("encodeURI = %q, want %q", m.Text(got.Str()), want)
	}

	// Verify decodeURI leaves percent-encoded reserved characters intact.
	dec, err := m.Invoke(m.GetGlobal("decodeURI"), vm.Undef(), []vm.Value{
		m.StrVal("https://example.com/a%2Fb%20c%23d%C3%A9"),
	})
	if err != nil {
		t.Fatalf("decodeURI failed: %v", err)
	}
	wantDec := "https://example.com/a%2Fb c%23dé"
	if m.Text(dec.Str()) != wantDec {
		t.Fatalf("decodeURI = %q, want %q", m.Text(dec.Str()), wantDec)
	}
}

func TestEncodeAndDecodeURIComponent(t *testing.T) {
	// Verify encodeURIComponent escapes reserved characters and round-trips through decodeURIComponent.
	m := vm.NewDefault()
	Setup(m)

	raw := "a/b?c=1&d=#e-_.!~*'()🚀"
	enc, err := m.Invoke(m.GetGlobal("encodeURIComponent"), vm.Undef(), []vm.Value{m.StrVal(raw)})
	if err != nil {
		t.Fatalf("encodeURIComponent failed: %v", err)
	}
	if strings.ContainsAny(m.Text(enc.Str()), "/?&=+#") {
		t.Fatalf("encodeURIComponent did not escape reserved chars: %q", m.Text(enc.Str()))
	}
	dec, err := m.Invoke(m.GetGlobal("decodeURIComponent"), vm.Undef(), []vm.Value{enc})
	if err != nil {
		t.Fatalf("decodeURIComponent failed: %v", err)
	}
	if m.Text(dec.Str()) != raw {
		t.Fatalf("round-trip = %q, want %q", m.Text(dec.Str()), raw)
	}
}

func TestURIErrorCases(t *testing.T) {
	// Verify lone surrogates fail encode* and malformed/overlong/surrogate UTF-8 fail decode*.
	m := vm.NewDefault()
	Setup(m)

	lone := vm.EncodeLoneSurrogate(0xD800)
	if _, err := m.Invoke(m.GetGlobal("encodeURI"), vm.Undef(), []vm.Value{m.StrVal(lone)}); err == nil {
		t.Fatal("expected URIError for lone surrogate")
	} else if !strings.Contains(err.Error(), "illegal UTF-16 sequence") {
		t.Fatalf("unexpected error: %v", err)
	}

	badInputs := []string{
		"%E0%80%AF",    // overlong '/'
		"%ED%A0%80",    // UTF-16 high surrogate U+D800
		"%F4%90%80%80", // > U+10FFFF
		"%2",           // truncated hex
		"%ZZ",          // invalid hex
		"%C2",          // truncated 2-byte UTF-8
		"%80",          // stray continuation byte
		"%C2%20",       // invalid continuation byte
	}
	for _, in := range badInputs {
		if _, err := m.Invoke(m.GetGlobal("decodeURIComponent"), vm.Undef(), []vm.Value{m.StrVal(in)}); err == nil {
			t.Fatalf("expected URIError for %q", in)
		}
	}
}

func TestDecodeDoublesMaxCodePointMark(t *testing.T) {
	// Decoding %F4%8F%BF%BF (U+10FFFF) must double the sentinel mark so it remains literal.
	got, ok := DecodeURIComponent("%F4%8F%BF%BF")
	if !ok {
		t.Fatal("expected U+10FFFF to decode")
	}
	want := string([]rune{vm.LoneSurrogateMark, vm.LoneSurrogateMark})
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDecodeReplacementCharAndLowercaseHex(t *testing.T) {
	// Valid UTF-8 for U+FFFD (%EF%BF%BD) must decode cleanly rather than fail as RuneError.
	got, ok := DecodeURIComponent("%ef%bf%bd")
	if !ok || got != "�" {
		t.Fatalf("DecodeURIComponent(%%ef%%bf%%bd) = (%q, %v), want (%q, true)", got, ok, "�")
	}
	gotURI, ok := DecodeURI("a%ef%bf%bdb")
	if !ok || gotURI != "a�b" {
		t.Fatalf("DecodeURI = (%q, %v), want (%q, true)", gotURI, ok, "a�b")
	}
}

func TestEncodeMarkedValidAndRunURIErrorPropagation(t *testing.T) {
	// A marked string containing a doubled literal mark (valid UTF-16) encodes cleanly.
	marked := string([]rune{vm.LoneSurrogateMark, vm.LoneSurrogateMark})
	enc, ok := EncodeURIComponent(marked)
	if !ok || enc != "%F4%8F%BF%BF" {
		t.Fatalf("EncodeURIComponent(marked U+10FFFF) = (%q, %v), want %%F4%%8F%%BF%%BF", enc, ok)
	}

	// A Symbol converts to its text, as psychoscript's String(sym) does.
	m := vm.NewDefault()
	Setup(m)
	r, err := m.Invoke(m.GetGlobal("encodeURI"), vm.Undef(), []vm.Value{vm.SymValue(uint32(vm.SymIterator))})
	if err != nil || m.Text(r.Str()) != "Symbol(Symbol.iterator)" {
		t.Fatalf("encodeURI(Symbol.iterator) = (%v, %v), want Symbol(Symbol.iterator)", r, err)
	}

	// Passing invalid raw UTF-8 to decode fails cleanly.
	if _, ok := DecodeURIComponent(string([]byte{0xff})); ok {
		t.Fatal("expected invalid raw UTF-8 to fail DecodeURIComponent")
	}
}
