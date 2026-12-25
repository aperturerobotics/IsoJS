package engine_test

import (
	"context"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestSnapshotSharesText checks that a snapshot grows with the text a session
// holds rather than with the square of it. Building one string a piece at a
// time leaves a string per step; a snapshot that wrote each out whole turned
// a few megabytes of agent output into gigabytes. Every case ends with a
// 256 KiB string whose steps add up to 512 MiB.
func TestSnapshotSharesText(t *testing.T) {
	const piece = `const p = "abcdefgh".repeat(8); `
	for name, src := range map[string]string{
		"append":        piece + `let s = ""; for (let i = 0; i < 4096; i++) s += p; __env.s = s;`,
		"prepend":       piece + `let s = ""; for (let i = 0; i < 4096; i++) s = p + s; __env.s = s;`,
		"append read":   piece + `let s = "", n = 0; for (let i = 0; i < 4096; i++) { s += p; n += s.charCodeAt(i) } __env.s = s;`,
		"kept prefixes": piece + `let s = ""; __env.all = []; for (let i = 0; i < 4096; i++) { s += p; s.charCodeAt(i); __env.all.push(s) } __env.s = s;`,
	} {
		t.Run(name, func(t *testing.T) {
			// Build the string, and save it with the session.
			makeSession := func() *engine.Session {
				s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
				s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
				return s
			}
			s1 := makeSession()
			if _, err := s1.EvalRawContext(context.Background(), src); err != nil {
				t.Fatal(err)
			}
			blob, err := s1.SaveSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			if limit := 4 << 20; len(blob) > limit {
				t.Errorf("snapshot of a 256 KiB string is %d bytes, want at most %d", len(blob), limit)
			}

			// The restored session, and the saved one, read the same text and
			// go on extending it.
			s2 := makeSession()
			if err := s2.RestoreSnapshot(blob); err != nil {
				t.Fatal(err)
			}
			const read = `const w = "abcdefgh".repeat(8 * 4096); __env.s += "z";
				[__env.s === w + "z", __env.s.length, (__env.all ?? [w.slice(0, 64)])[0].length].join()`
			for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
				val, err := s.EvalRawContext(context.Background(), read)
				if err != nil {
					t.Fatalf("%s: %v", which, err)
				}
				if got, want := s.Format(val), `"true,262145,64"`; got != want {
					t.Errorf("%s session reads %s, want %s", which, got, want)
				}
			}
		})
	}
}
