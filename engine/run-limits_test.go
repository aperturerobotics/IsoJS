package engine_test

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// longLoops are built-ins that loop over a native without calling the program,
// so nothing but their own steps can end them. inf gives endless values, huge
// is a list of 9 million keys, and text a string of 9 million units.
var longLoops = []struct{ name, src string }{
	{"chunks", "it(1).chunks(9e6).next()"},
	{"windows", "it(1).windows(9e6).next()"},
	{"large windows", "const w = it(1).windows(300000); while (true) w.next()"},
	{"join", "it(1).join()"},
	{"includes", "it(1).includes(2)"},
	{"zip", "Iterator.zip({ [Symbol.iterator]: () => inf([]) })"},
	{"zip padding", "const many = { [Symbol.iterator]: () => inf([]) }; Iterator.zip(new Array(9e6).fill([]), { mode: 'longest', padding: many })"},
	{"concat", "Iterator.concat(...new Array(100000).fill([])).drop(Infinity).next(); while (true) Iterator.concat([]).next()"},
	{"drop", "it(1).drop(Infinity).next()"},
	{"filter", "it(1).filter(Boolean.bind(null, 0)).next()"},
	{"flatMap", "it(1).flatMap(Object.bind(null, [])).next()"},
	{"toArray", "it(1).toArray()"},
	{"forEach", "it(1).forEach(Boolean)"},
	{"some", "it(1).some(Boolean.bind(null, 0))"},
	{"reduce", "it(1).reduce(Object)"},
	{"proxy ownKeys", "Reflect.ownKeys(new Proxy({}, { ownKeys: () => huge('k') }))"},
	{"zipKeyed", "Iterator.zipKeyed(new Proxy({}, { ownKeys: () => huge('k') }))"},
	{"proxy JSON", "JSON.stringify(new Proxy(new Array(9e6), {}))"},
	{"for in over an endless chain", "const h = {}, p = new Proxy({}, h); h.getPrototypeOf = Object.bind(null, p); for (const k in p);"},
	{"instanceof over an endless chain", "const h = {}, p = new Proxy({}, h); h.getPrototypeOf = Object.bind(null, p); p instanceof Map"},
	{"string object keys", "Object.keys(new String(text))"},
	{"string object ownKeys", "Reflect.ownKeys(new String(text))"},
	{"string object for in", "for (const k in new String(text));"},
}

// longLoopPrelude defines what longLoops use.
const longLoopPrelude = `
	const inf = value => ({ next: Object.bind(null, { value, done: false }) }), it = value => Iterator.from(inf(value));
	const huge = key => Object.create(new Proxy({}, { get: String.bind(null, key) }), { length: { value: 9e6 } });
	const text = 'x'.repeat(9e6);
`

// TestLongLoopsStop checks that a time limit, a step limit and an interrupt
// each end every loop, and end it as what they are.
func TestLongLoopsStop(t *testing.T) {
	// Run a case under limits and return the error that ended it.
	run := func(t *testing.T, src string, limits vm.Limits, start func(*engine.Session)) string {
		t.Helper()
		limits.AllowCircular = true
		s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true, Limits: limits})
		done := make(chan error, 1)
		go func() {
			_, err := s.EvalProgram(longLoopPrelude + src)
			done <- err
		}()
		start(s)
		select {
		case err := <-done:
			if err == nil {
				return "none"
			}
			return err.Error()
		case <-time.After(20 * time.Second):
			t.Fatal("still running")
			return ""
		}
	}

	// Each limit ends each loop.
	for _, c := range longLoops {
		t.Run(strings.ReplaceAll(c.name, " ", "-"), func(t *testing.T) {
			ms, steps := uint64(100), uint64(50_000)
			if got := run(t, c.src, vm.Limits{TimeoutMS: &ms}, func(*engine.Session) {}); !strings.Contains(got, "timed out") {
				t.Errorf("time limit: %s", got)
			}
			if got := run(t, c.src, vm.Limits{MaxSteps: &steps}, func(*engine.Session) {}); !strings.Contains(got, "more than 50000 steps") {
				t.Errorf("step limit: %s", got)
			}
			if got := run(t, c.src, vm.Limits{}, func(s *engine.Session) {
				time.Sleep(50 * time.Millisecond)
				s.VM().Interrupt()
			}); !strings.Contains(got, "interrupted") {
				t.Errorf("interrupt: %s", got)
			}
		})
	}
}

// TestZipLimit checks that zip takes no more iterators than an array holds.
func TestZipLimit(t *testing.T) {
	limit := uint64(100)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, DefineGlobalThis: true, Limits: vm.Limits{MaxArrayLength: &limit}})
	val, err := s.EvalProgram(longLoopPrelude + `
		let closed = 0; const src = { [Symbol.iterator]: () => ({ next: () => ({ value: [], done: false }), return() { closed++; return {} } }) };
		const err = f => { try { return f() } catch (e) { return e.name } };
		[err(() => Iterator.zip(src)), closed, [...Iterator.zip(new Array(100).fill([1]))][0].length].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.VM().Text(val.Str()), "RangeError,1,100"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// TestZipSteps checks that each pass zip makes over its 20,000 iterators spends
// a step for each, beside what opening and stepping them costs.
func TestZipSteps(t *testing.T) {
	for _, c := range []struct {
		name, setup, src string
		want             uint64
	}{
		{"row", "globalThis.z = Iterator.zip(new Array(20000).fill([1]))", "z.next()", 19_000},
		{"padding", "globalThis.a = new Array(20000).fill([1])", "Iterator.zip(a, { mode: 'longest', padding: a })", 3_050_000},
		{"keyed row", "globalThis.z = Iterator.zipKeyed(new Array(20000).fill([1]))", "z.next()", 39_000},
		{"keyed padding", "globalThis.a = new Array(20000).fill([1])", "Iterator.zipKeyed(a, { mode: 'longest', padding: a })", 3_050_000},
		{"strict end", "globalThis.z = Iterator.zip(new Array(20000).fill([]), { mode: 'strict' })", "z.next()", 1_010_000},
		{"close", "globalThis.z = Iterator.zip(new Array(20000).fill([1])); z.next()", "z.return()", 19_000},
	} {
		limit := uint64(1 << 40)
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			Stdout: io.Discard, DefineGlobalThis: true, Limits: vm.Limits{MaxSteps: &limit},
		})
		steps := func(src string) uint64 {
			if _, err := s.EvalProgram(src); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			return s.VM().Host.Meter.Steps
		}
		steps(c.setup)
		if got := steps(c.src); got < c.want {
			t.Errorf("%s spent %d steps, want at least %d", c.name, got, c.want)
		}
	}
}
