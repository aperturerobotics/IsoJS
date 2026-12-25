package strbuiltin

import (
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// TestUnchangedTextIsReceiver checks that a String method whose result is
// its receiver's whole text returns the receiver's own string, as
// psychoscript returns its StrId, and that a method that changed the text,
// or rebuilt equal text the reference also rebuilds, returns a new string.
func TestUnchangedTextIsReceiver(t *testing.T) {
	v := jsvm.New(jsvm.RunHost{}, jsvm.Limits{}, jsvm.NewStrings())
	num := jsvm.NumVal
	re := func(pattern, flags string) jsvm.Value {
		r, err := newLiveRegExp(v, pattern, flags)
		if err != nil {
			t.Fatalf("RegExp /%s/%s: %v", pattern, flags, err)
		}
		return r
	}
	replace := strMethod("replace", lReplace(false))
	cases := []struct {
		name string
		fn   jsvm.HostFn
		recv string
		args []jsvm.Value
		same bool
	}{
		{"toString", strMethod("toString", lIdentity), "abc", nil, true},
		{"trim", strMethod("trim", mapBody(func(s string) string { return trimJS(s, true, true) })), "abc", nil, true},
		{"trim", strMethod("trim", mapBody(func(s string) string { return trimJS(s, true, true) })), " abc", nil, false},
		{"toUpperCase", strMethod("toUpperCase", mapBody(toUpperFull)), "ABC", nil, true},
		{"toUpperCase", strMethod("toUpperCase", mapBody(toUpperFull)), "abc", nil, false},
		{"toUpperCase", strMethod("toUpperCase", mapBody(toUpperFull)), "É", nil, false},
		{"padStart", strMethod("padStart", lPad(true)), "abc", []jsvm.Value{num(2)}, true},
		{"padStart", strMethod("padStart", lPad(true)), "abc", []jsvm.Value{num(5)}, false},
		{"replace", strMethod("replace", lReplace(false)), "abc", []jsvm.Value{lstr(v, "x"), lstr(v, "y")}, true},
		{"replace", strMethod("replace", lReplace(false)), "abc", []jsvm.Value{lstr(v, "b"), lstr(v, "y")}, false},
		{"replace /x/", replace, "abc", []jsvm.Value{re("x", ""), lstr(v, "y")}, true},
		{"replace /x/g", replace, "abc", []jsvm.Value{re("x", "g"), lstr(v, "y")}, true},
		{"replace /b/", replace, "abc", []jsvm.Value{re("b", ""), lstr(v, "y")}, false},
		{"replace /b/g", replace, "abc", []jsvm.Value{re("b", "g"), lstr(v, "y")}, false},
		{"slice", unitMethod("slice", unitBodies["slice"]), "abc", []jsvm.Value{num(0)}, true},
		{"slice", unitMethod("slice", unitBodies["slice"]), "abc", []jsvm.Value{num(1)}, false},
		{"substring", unitMethod("substring", unitBodies["substring"]), "abc", []jsvm.Value{num(0), num(9)}, true},
		{"substr", unitMethod("substr", unitBodies["substr"]), "abc", []jsvm.Value{num(0), num(2)}, false},
	}
	for _, c := range cases {
		recv := lstr(v, c.recv)
		r, err := c.fn(v, recv, c.args, 0)
		if err != nil {
			t.Fatalf("%s(%q): %v", c.name, c.recv, err)
		}
		if got := r.Kind == jsvm.KindStr && r.Str() == recv.Str(); got != c.same {
			t.Errorf("%s(%q) returned the receiver = %v, want %v", c.name, c.recv, got, c.same)
		}
	}
}

// TestUnitPairRelease checks that a pooled pair keeps up to builderMax bytes
// of buffers, counting two for each unit, and no more.
func TestUnitPairRelease(t *testing.T) {
	// Buffers at the limit stay.
	kept := &unitPair{a: make([]uint16, builderMax/4), b: make([]uint16, builderMax/4)}
	kept.release()
	if kept.a == nil || kept.b == nil {
		t.Error("release dropped buffers of builderMax bytes")
	}

	// One more unit drops both.
	big := &unitPair{a: make([]uint16, builderMax/4), b: make([]uint16, builderMax/4+1)}
	big.release()
	if big.a != nil || big.b != nil {
		t.Error("release kept buffers past builderMax bytes")
	}
}
