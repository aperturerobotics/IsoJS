package engine_test

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// evalTurn runs src as one turn of s and returns its formatted result, or the
// error's text after "! ".
func evalTurn(s *engine.Session, src string) string {
	val, err := s.Eval(src)
	if err != nil {
		return "! " + err.Error()
	}
	return s.Format(val)
}

// checkTurns runs turns in s, each a source and the result it must give.
func checkTurns(t *testing.T, s *engine.Session, turns [][2]string) {
	t.Helper()
	for _, turn := range turns {
		if got := evalTurn(s, turn[0]); got != turn[1] {
			t.Errorf("%s\n got %s\nwant %s", turn[0], got, turn[1])
		}
	}
}

// TestTurnsShareBindings checks that a top-level variable is one binding for
// the turn that declares it, the closures that captured it and every later
// turn, in a session with a globalThis and in one without.
func TestTurnsShareBindings(t *testing.T) {
	const none = "undefined"
	for _, tc := range []struct {
		name  string
		turns [][2]string
	}{
		{"closure writes let", [][2]string{{"let d = 0; const f = () => { d++; }", none}, {"f()", none}, {"d", "1"}, {"f(); f(); d", "3"}}},
		{"turn writes captured let", [][2]string{{"let d = 0; const f = () => d", none}, {"d = 5", "5"}, {"f()", "5"}, {"d += 2; f()", "7"}, {"[d] = [9]; f()", "9"}}},
		{"turn writes plain let", [][2]string{{"let d = 0", none}, {"d++", "0"}, {"const g = () => ++d", none}, {"g()", "2"}, {"d", "2"}}},
		{"nested and async closures", [][2]string{
			{"let n = 0; const mk = () => () => { n += 10 }; const later = async () => { await null; n++ }", none},
			{"mk()()", none}, {"await later()", none}, {"n", "11"},
		}},
		{"destructured", [][2]string{{"let { a, b: [c] } = { a: 1, b: [2] }; const s = () => { a = c; c = 7 }", none}, {"s()", none}, {"a + c", "9"}}},
		{"class", [][2]string{{"class C { static make() { return new C().v } v = 1 }", none}, {"C = class { v = 2 }; new C().v", "2"}, {"typeof C", `"function"`}}},
		{"const", [][2]string{
			{"const c = 1; const o = { n: 1 }; const w = () => { c = 3 }", none},
			{"c = 2", "! Error: Cannot assign to constant 'c'."}, {"c++", "! Error: Cannot assign to constant 'c'."},
			{"w()", "! Error: Cannot assign to constant 'c'."}, {"o.n = 4; c + o.n", "5"},
		}},
		{"redeclared let is new", [][2]string{{"let x = 1; const g = () => x", none}, {"let x = 2", none}, {"[g(), x].join()", `"1,2"`}, {"const x = 3", none}, {"x = 4", "! Error: Cannot assign to constant 'x'."}, {"let x = 5; x = 6; x", "6"}}},
		{"redeclared in one turn", [][2]string{{"let x = 1", none}, {"let x = 2; let x = 3", "! SyntaxError: SyntaxError: Identifier 'x' has already been declared. Code must be plain JavaScript written as a program body."}, {"x", "1"}}},
		{"redeclared var is shared", [][2]string{{"var x = 1; const g = () => x", none}, {"var x", none}, {"x", "1"}, {"var x = 2; for (var x = 3; x < 6; x++) {}", none}, {"g()", "6"}}},
		{"redeclared function is shared", [][2]string{{"function h() { return 1 } function g() { return h() }", none}, {"function h() { return 2 }", none}, {"g()", "2"}}},
		{"let after var and back", [][2]string{{"var x = 1; const g = () => x", none}, {"let x = 2", none}, {"x", "2"}, {"var x = 3", none}, {"x", "3"}, {"x = 4; x", "4"}, {"g() !== 2", "true"}}},
		{"shadowed", [][2]string{{"let x = 1", none}, {"const f = (x) => { x = 9; { let x = 8; x++ } return x }; f(0)", "9"}, {"{ let x = 5; x++ } x", "1"}}},
		{"shadows a builtin", [][2]string{{"let Map = 1; const f = () => { Map++ }", none}, {"f()", none}, {"Map", "2"}}},
		{"declared after its reader", [][2]string{{"const g = () => late", none}, {"g()", "! Error: Unknown identifier 'late'."}, {"let late = 3", none}, {"late = 4; g()", "4"}}},
		{"dead zone", [][2]string{{"const g = () => z; let got; try { g() } catch (e) { got = e.name } let z = 1; got", `"ReferenceError"`}, {"g()", "1"}, {"typeof z", `"number"`}}},
		{"failed turn binds no let", [][2]string{{"let k = 1", none}, {"let k = 2, j = 3; throw new Error('x')", "! Error: x"}, {"k", "1"}, {"typeof j", `"undefined"`}, {"j", "! Error: Unknown identifier 'j'."}}},
		{"unbound", [][2]string{{"nope = 1", "! Error: Unknown identifier 'nope'."}, {"NaN = 1", "! Error: Cannot assign to constant 'NaN'."}, {"undefined = 1", "! Error: Cannot assign to constant 'undefined'."}}},
		{"result", [][2]string{{"let a = 1; a++", "1"}, {"a", "2"}, {"let b = 1\n;[b].length", "1"}, {"const o = { x: 1 }; return o", "{ x: 1 }"}}},
	} {
		for which, std := range map[string]bool{"plain": false, "globalThis": true} {
			t.Run(tc.name+"/"+which, func(t *testing.T) {
				checkTurns(t, engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: std}), tc.turns)
			})
		}
	}
}

// TestTurnsAbandoned checks that a turn still waiting when its Eval returned
// does not replace a later turn's variable once it goes on.
func TestTurnsAbandoned(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard})
	checkTurns(t, s, [][2]string{
		{"let go, ran = false; const p = new Promise(r => { go = r }); 0", "0"},
		{"let x = 1; await p; ran = true; 0", "{}"},
		{"let x = 2; go()", "undefined"},
		{"for (let i = 0; i < 9; i++) await null; ran", "true"},
		{"x", "2"},
	})
}

// TestTurnsGlobalThis checks that a turn's vars and functions are properties of
// globalThis, which either name changes, and that its let, const and class
// bindings are not, but hide a property of their name.
func TestTurnsGlobalThis(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	checkTurns(t, s, [][2]string{
		{"var v = 1; const f = () => { v++ }; function h() { return v }", "undefined"},
		{"f(); [v, globalThis.v, h === globalThis.h].join()", `"2,2,true"`},
		{"globalThis.v = 7; h()", "7"},
		{"let l = 1; class K {}", "undefined"},
		{"['l' in globalThis, 'K' in globalThis, 'v' in globalThis].join()", `"false,false,true"`},
		{"globalThis.p = 1; p = 2; globalThis.p", "2"},
		{"let p = 5; p++; [p, globalThis.p].join()", `"6,2"`},
		{"Object.defineProperty(globalThis, 'ro', { value: 1 }); 0", "0"},
		{"let threw; try { ro = 2 } catch (e) { threw = e.name } threw + ro", `"TypeError1"`},
		{"var g = globalThis; g.g === g", "true"},
		{"globalThis.v = { get back() { return v } }; v.back === v", "true"},
	})
}

// TestTurnsSharedWithPrograms checks that a program, a module and the host read
// a turn's binding live, that a program may assign to it, and that a global the
// host sets takes its place.
func TestTurnsSharedWithPrograms(t *testing.T) {
	for which, std := range map[string]bool{"plain": false, "globalThis": true} {
		t.Run(which, func(t *testing.T) {
			// Change the binding from a closure, then read it everywhere.
			s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: std})
			checkTurns(t, s, [][2]string{{"let d = 0; const f = () => ++d; const g = () => d; var v = 1", "undefined"}, {"f()", "1"}})
			if got := s.VM().GetGlobal("d"); got.Num != 1 {
				t.Errorf("the host reads %+v, want 1", got)
			}
			if got := evalText(t, s, "d += 4; f(); v = 3; d"); got != "6" {
				t.Errorf("a program reads %s, want 6", got)
			}
			checkTurns(t, s, [][2]string{{"g()", "6"}, {"v", "3"}})
			if got := s.VM().GetGlobal("v"); got.Num != 3 {
				t.Errorf("the host reads var %+v, want 3", got)
			}

			// Replace it, which its own closures do not see.
			checkTurns(t, s, [][2]string{{"const late = () => d", "undefined"}})
			s.SetGlobal("d", vm.NumValue(50))
			checkTurns(t, s, [][2]string{{"[d, late(), g()].join()", `"50,50,6"`}})
			names := s.VarNames()
			for _, name := range []string{"d", "f", "g", "v", "late"} {
				if !slices.Contains(names, name) {
					t.Errorf("VarNames lacks %s: %v", name, names)
				}
			}
		})
	}
}

// TestTurnsHostGlobal checks that the host reads a global it defined as programs
// do once one assigned to it, by its bare name or through globalThis, also from
// a restored snapshot, and that a value the host sets later replaces both.
func TestTurnsHostGlobal(t *testing.T) {
	// Assign to a host global each way and compare both reads.
	cfg := engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true}
	s := engine.NewSessionWithConfig(cfg)
	s.SetGlobal("h", vm.NumValue(1))
	check := func(s *engine.Session, src string, want float64) {
		t.Helper()
		if src != "" {
			evalTurn(s, src)
		}
		if got := s.VM().GetGlobal("h"); got.Kind != vm.KindNum || got.Num != want {
			t.Errorf("after %q the host reads %+v, want %v", src, got, want)
		}
		text := vm.FormatNumber(want)
		checkTurns(t, s, [][2]string{{"[h, globalThis.h].join()", `"` + text + "," + text + `"`}})
	}
	check(s, "", 1)
	check(s, "h = 2", 2)
	check(s, "globalThis.h = 3", 3)
	check(s, "const bump = () => { h++ }; bump()", 4)

	// Read the assigned value from a restored session.
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := engine.NewSessionWithConfig(cfg)
	if err := restored.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	check(restored, "", 4)

	// Define it again from the host.
	s.SetGlobal("h", vm.NumValue(9))
	check(s, "", 9)

	// A getter that replaced it runs code, so the host reads no stale value.
	checkTurns(t, s, [][2]string{{"Object.defineProperty(globalThis, 'h', { get: () => 7 }); h", "7"}})
	if val, ok := s.VM().LookupGlobal(s.VM().Atoms.Intern("h")); ok {
		t.Errorf("the host reads %+v for a getter, want unbound", val)
	}
}

// TestTurnsCollect checks that the collector keeps what a binding holds after a
// closure or a later turn wrote it, and frees what a replaced binding held.
func TestTurnsCollect(t *testing.T) {
	const churn = "for (let i = 0; i < 60000; i++) { ({ i, s: 'x' + i }) } 0"
	for which, std := range map[string]bool{"plain": false, "globalThis": true} {
		t.Run(which, func(t *testing.T) {
			// Write each kind of binding between collections.
			s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: std, Limits: vm.Limits{Collect: true}})
			checkTurns(t, s, [][2]string{
				{"let a = 0, b = 0; var c = 0; const set = () => { a = { t: 'cl' + 'osure' } }", "undefined"},
				{"set(); b = { t: 'tu' + 'rn' }; c = { t: 'va' + 'r' }; 0", "0"},
				{churn, "0"}, {churn, "0"},
				{"[a.t, b.t, c.t].join()", `"closure,turn,var"`},
			})
			if runs, err := s.VM().CollectStats(); err != nil || runs == 0 {
				t.Fatalf("%d collections ran, %v", runs, err)
			}

			// Redeclare one name often. A later collection must free the old
			// values, which the short turns are too brief to run themselves.
			for range 200 {
				if got := evalTurn(s, "let big = Array(1000).fill({}).map((_, i) => ({ i })); const use = () => big; 0"); got != "0" {
					t.Fatal(got)
				}
			}
			checkTurns(t, s, [][2]string{{strings.Replace(churn, "60000", "600000", 1), "0"}, {"use().length + big[999].i", "1999"}})
			if live := s.VM().Heap.Live(); live > 100_000 {
				t.Errorf("%d objects are live after 200 redeclared arrays of 1000", live)
			}
		})
	}
}

// TestTurnsSnapshot checks that a restored session shares each binding between
// closures and turns as the saved one did.
func TestTurnsSnapshot(t *testing.T) {
	for which, std := range map[string]bool{"plain": false, "globalThis": true} {
		t.Run(which, func(t *testing.T) {
			// Save bindings that a closure changed.
			cfg := engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: std}
			s1 := engine.NewSessionWithConfig(cfg)
			checkTurns(t, s1, [][2]string{
				{"let d = 0; const c = { t: 'kept' }; var v = 1; const f = () => { d++; v++ }; const g = () => d + ',' + v", "undefined"},
				{"f()", "undefined"},
			})
			blob, err := s1.SaveSnapshot()
			if err != nil {
				t.Fatal(err)
			}

			// Restore into a session that had bindings of its own.
			s2 := engine.NewSessionWithConfig(cfg)
			checkTurns(t, s2, [][2]string{{"let d = 'old', other = 1; const f = () => d", "undefined"}})
			if err := s2.RestoreSnapshot(blob); err != nil {
				t.Fatal(err)
			}
			checkTurns(t, s2, [][2]string{
				{"g()", `"1,2"`}, {"f(); d", "2"}, {"d = 10; v = 20; g()", `"10,20"`},
				{"c = 1", "! Error: Cannot assign to constant 'c'."}, {"c.t", `"kept"`},
				{"var v = 30; g()", `"10,30"`}, {"typeof other", `"undefined"`},
			})
			if names := strings.Join(s2.VarNames(), " ") + " "; !strings.Contains(names, "d ") || !strings.Contains(names, "v ") {
				t.Errorf("VarNames lacks d or v: %s", names)
			}

			// The saved session goes on by itself.
			checkTurns(t, s1, [][2]string{{"f(); g()", `"2,3"`}})
		})
	}
}
