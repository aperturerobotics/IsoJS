package engine_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

func mapResolver(files map[string]string) engine.ModuleResolver {
	return func(referrer, specifier string) (engine.ModuleSource, error) {
		id := engine.ResolvePathSpecifier(referrer, specifier)
		src, ok := files[id]
		if !ok {
			return engine.ModuleSource{}, fmt.Errorf("module not found: %s (from %s)", specifier, referrer)
		}
		return engine.ModuleSource{ID: id, Source: src}, nil
	}
}

func TestESModuleExportsImportsAndReexports(t *testing.T) {
	files := map[string]string{
		"/lib/math.js": `
			export const PI = 3;
			export let factor = 2;
			export function setFactor(n) { factor = n; }
			export class Adder {
				constructor(base) { this.base = base; }
				add(x) { return this.base + x; }
			}
			export default function mul(a, b) { return a * b * factor; }
		`,
		"/lib/barrel.js": `
			export { PI as pi, setFactor } from './math.js';
			export * from './math.js';
			export * as mathNs from './math.js';
		`,
		"/app/main.js": `
			import mul, { pi, factor, setFactor, Adder, mathNs } from '../lib/barrel.js';
			const before = factor;
			setFactor(5);
			const after = factor;
			const nsAfter = mathNs.factor;
			const sum = new Adder(10).add(pi);
			const prod = mathNs.default(2, 3);
			export const result = { before, after, nsAfter, sum, prod, metaUrl: import.meta.url };
		`,
	}

	var out bytes.Buffer
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout:         &out,
		Limits:         vm.Limits{Collect: true},
		ModuleResolver: mapResolver(files),
	})

	ns, err := s.ImportModule(context.Background(), "/app/main.js")
	if err != nil {
		t.Fatalf("ImportModule failed: %v", err)
	}
	res := s.VM().GetObj(ns.Obj(), s.VM().Atoms.Intern("result"))
	if res.Kind != vm.KindObj {
		t.Fatalf("expected result object, got %v", res.Kind)
	}
	getNum := func(k string) float64 {
		v := s.VM().GetObj(res.Obj(), s.VM().Atoms.Intern(k))
		if v.Kind != vm.KindNum {
			t.Fatalf("result.%s: expected num, got %v", k, v.Kind)
		}
		return v.Num
	}
	if got := getNum("before"); got != 2 {
		t.Fatalf("before = %v, want 2", got)
	}
	if got := getNum("after"); got != 5 {
		t.Fatalf("after = %v, want 5 (live binding)", got)
	}
	if got := getNum("nsAfter"); got != 5 {
		t.Fatalf("nsAfter = %v, want 5 (live namespace binding)", got)
	}
	if got := getNum("sum"); got != 13 {
		t.Fatalf("sum = %v, want 13", got)
	}
	if got := getNum("prod"); got != 30 {
		t.Fatalf("prod = %v, want 30", got)
	}
	metaVal := s.VM().GetObj(res.Obj(), s.VM().Atoms.Intern("metaUrl"))
	if metaVal.Kind != vm.KindStr || s.VM().Text(metaVal.Str()) != "/app/main.js" {
		t.Fatalf("import.meta.url = %v, want /app/main.js", metaVal)
	}
}

func TestESModuleCircularAndSingleEval(t *testing.T) {
	files := map[string]string{
		"/counter.js": `
			export let loads = 0;
			loads++;
		`,
		"/a.js": `
			import { loads } from './counter.js';
			import { fromB } from './b.js';
			export function fromA() { return 'A:' + loads; }
			export const seen = fromB();
		`,
		"/b.js": `
			import { loads } from './counter.js';
			import { fromA } from './a.js';
			export function fromB() { return 'B:' + fromA() + ':' + loads; }
		`,
	}

	s := engine.NewSessionWithConfig(engine.SessionConfig{
		ModuleResolver: mapResolver(files),
	})
	ns, err := s.ImportModule(context.Background(), "/a.js")
	if err != nil {
		t.Fatalf("ImportModule circular failed: %v", err)
	}
	seen := s.VM().GetObj(ns.Obj(), s.VM().Atoms.Intern("seen"))
	if seen.Kind != vm.KindStr || s.VM().Text(seen.Str()) != "B:A:1:1" {
		t.Fatalf("seen = %q, want %q", s.VM().Text(seen.Str()), "B:A:1:1")
	}
}

func TestESModuleDynamicImportAndTopLevelAwait(t *testing.T) {
	files := map[string]string{
		"/sub/lazy.js": `
			const v = await Promise.resolve(41);
			export const answer = v + 1;
			export const url = import.meta.url;
		`,
		"/entry.js": `
			export async function run() {
				const mod = await import('./sub/lazy.js');
				return mod.answer + '@' + mod.url;
			}
			export const out = await run();
		`,
	}

	s := engine.NewSessionWithConfig(engine.SessionConfig{
		ModuleResolver: mapResolver(files),
	})
	ns, err := s.ImportModule(context.Background(), "/entry.js")
	if err != nil {
		t.Fatalf("ImportModule dynamic/TLA failed: %v", err)
	}
	out := s.VM().GetObj(ns.Obj(), s.VM().Atoms.Intern("out"))
	if out.Kind != vm.KindStr || s.VM().Text(out.Str()) != "42@/sub/lazy.js" {
		t.Fatalf("out = %q, want %q", s.VM().Text(out.Str()), "42@/sub/lazy.js")
	}
}

func TestESModuleImportBindingIsConst(t *testing.T) {
	files := map[string]string{
		"/dep.js":  `export let x = 1;`,
		"/main.js": `import { x } from './dep.js'; x = 2;`,
	}
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		ModuleResolver: mapResolver(files),
	})
	_, err := s.ImportModule(context.Background(), "/main.js")
	if err == nil || !strings.Contains(err.Error(), "Cannot assign to constant") {
		t.Fatalf("expected const assignment error, got %v", err)
	}
}

func TestProxyGetTrap(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		DefineGlobalThis: true,
		Limits:           vm.Limits{Collect: true},
	})
	val, err := s.EvalProgram(`
		const target = { released: true, direct: 7 };
		const p = new Proxy(target, {
			get(t, prop) {
				if (prop === 'released') return true;
				if (typeof prop === 'symbol') return 'sym-hit';
				if (prop === 'boom') throw new Error('released-client');
				return t[prop];
			}
		});
		let threw = false;
		try { void p.boom; } catch (e) { threw = e.message === 'released-client'; }
		const p2 = new Proxy(target, {});
		JSON.stringify([p.released, p[Symbol.toStringTag], p.direct, threw, p2.direct]);
	`)
	if err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := `[true,"sym-hit",7,true,7]`
	if val.Kind != vm.KindStr || s.VM().Text(val.Str()) != want {
		t.Fatalf("got %q, want %q", s.VM().Text(val.Str()), want)
	}
}

func TestExtendsBuiltin(t *testing.T) {
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		DefineGlobalThis: true,
		Limits:           vm.Limits{AllowFunctionConstructors: true, Collect: true},
	})
	val, err := s.EvalProgram(`
		class MyObj extends Object {
			constructor(v) { super(); this.v = v; }
			double() { return this.v * 2; }
		}
		class MyMap extends Map {
			getOr(k, d) { return this.has(k) ? this.get(k) : d; }
		}
		const o = new MyObj(21);
		const m = new MyMap([['a', 9]]);
		const s1 = Symbol('priv');
		const s2 = Symbol('priv');
		const obj = { [s1]: 11 };
		function ES5(x) { this.x = x; }
		ES5.prototype.triple = function() { return this.x * 3; };
		const e5 = new ES5(7);
		function FreshCtor() {}
		const fresh = new FreshCtor();
		const freshOK = Object.getPrototypeOf(fresh) === FreshCtor.prototype && Object.getPrototypeOf(fresh) !== Object.prototype;
		const PDate = new Proxy(class extends Date { constructor(...a) { super(a.length ? a[0] : 0); } }, {
			apply() { return "epoch"; },
		});
		const pConstruct = new PDate().toISOString();
		const pApply = PDate();
		JSON.stringify([o instanceof MyObj, o instanceof Object, o.double(), m instanceof MyMap, m.getOr('a', 0), m.getOr('b', 5), s1 !== s2, s1.description, obj[s1], e5 instanceof ES5, e5.triple(), freshOK, pConstruct, pApply]);
	`)
	if err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	want := `[true,true,42,true,9,5,true,"priv",11,true,21,true,"1970-01-01T00:00:00.000Z","epoch"]`
	if val.Kind != vm.KindStr || s.VM().Text(val.Str()) != want {
		t.Fatalf("got %q, want %q", s.VM().Text(val.Str()), want)
	}
}

// TestESModuleCanceledWhileCompiling checks that ending the context of
// ImportModule stops the compile of a large module, and that the session can
// load the module again afterwards.
func TestESModuleCanceledWhileCompiling(t *testing.T) {
	// A module that takes seconds to compile, and a small one in its place
	// for the second import.
	source := strings.Repeat("(() => { const a = [1, 2, 3]; return a.map((x) => x * 2); })();\n", 200000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := make(chan time.Time, 1)
	s := engine.NewSessionWithConfig(engine.SessionConfig{
		ModuleResolver: func(_, specifier string) (engine.ModuleSource, error) {
			time.AfterFunc(20*time.Millisecond, func() {
				canceled <- time.Now()
				cancel()
			})
			return engine.ModuleSource{ID: specifier, Source: source}, nil
		},
	})

	// The import returns the context's error at once.
	_, err := s.ImportModule(ctx, "/plugin.js")
	returned := time.Now()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled import = %v, want context.Canceled", err)
	}
	if late := returned.Sub(<-canceled); late > 500*time.Millisecond {
		t.Errorf("import returned %v after its context was canceled", late)
	}

	// The failed import left no module behind.
	source = "export const x = 1;"
	if _, err := s.ImportModule(context.Background(), "/plugin.js"); err != nil {
		t.Fatal(err)
	}
}

// largeSource takes seconds to compile.
var largeSource = strings.Repeat("(() => { const a = [1, 2, 3]; return a.map((x) => x * 2); })();\n", 200000)

// TestCanceledWhileCompilingSource checks that ending a run's context stops
// what it compiles at once with the context's own error: a REPL turn, which is
// parsed twice before it compiles.
func TestCanceledWhileCompilingSource(t *testing.T) {
	for name, run := range map[string]func(context.Context, *engine.Session) error{
		"EvalContext": func(ctx context.Context, s *engine.Session) error {
			_, err := s.EvalContext(ctx, largeSource)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			// End the context while the first parse or compile runs.
			s := engine.NewSessionWithConfig(engine.SessionConfig{})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			start := time.Now()
			if err := run(ctx, s); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("canceled run = %v, want context.DeadlineExceeded", err)
			}
			if took := time.Since(start); took > 500*time.Millisecond {
				t.Errorf("the run returned %v after it started", took)
			}

			// The session runs again.
			if val, err := s.Eval("1 + 1"); err != nil || s.Format(val) != "2" {
				t.Fatalf("next turn = %v, %v, want 2", s.Format(val), err)
			}
		})
	}
}
