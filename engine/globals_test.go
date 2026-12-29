package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
)

// TestGlobalThisReads checks that a bare global name reads globalThis's own
// property while the object changes under it: a deleted key moves the later
// ones, a deleted name goes unbound and comes back elsewhere, and a data
// property becomes a getter.
func TestGlobalThisReads(t *testing.T) {
	// Read the same names from one function, so its reads are warm.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	val, err := s.EvalProgram(`
		globalThis.ga = 1; globalThis.gb = 2; globalThis.gc = 3;
		const read = () => [typeof ga, typeof gb === 'undefined' ? 'unbound' : gb, gc].join();
		const out = [read(), read()];
		delete globalThis.ga; out.push(read());
		delete globalThis.gb; out.push(read());
		globalThis.gb = 'back'; out.push(read());
		let n = 0;
		Object.defineProperty(globalThis, 'gc', { get: () => ++n, configurable: true });
		out.push(read(), read());
		Object.defineProperty(globalThis, 'gc', { get() { throw new Error('gone') } });
		try { read() } catch (e) { out.push(e.message) }
		try { ga } catch (e) { out.push(e.name) }
		out.join('|');
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Each read must show the object as it is.
	want := "number,2,3|number,2,3|undefined,2,3|undefined,unbound,3|undefined,back,3|undefined,back,1|undefined,back,2|gone|ReferenceError"
	if got := s.VM().Text(val.Str()); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// TestGlobalThisLexicalBindingTDZ checks that reading a bound top-level lexical
// variable before initialization throws ReferenceError even with globalThis
// enabled and globalReadLeaf active, then reads its value once initialized.
func TestGlobalThisLexicalBindingTDZ(t *testing.T) {
	// Exercise TDZ before let initialization and warm reads after initialization.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true})
	val, err := s.EvalProgram(`
		function readTDZ() { return topLex; }
		let caught = "";
		try {
			readTDZ();
		} catch (e) {
			caught = e.name;
		}
		let topLex = 42;
		caught + ":" + readTDZ() + ":" + readTDZ();
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Confirm the pre-init read threw ReferenceError and post-init reads return 42.
	want := "ReferenceError:42:42"
	if got := s.VM().Text(val.Str()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
