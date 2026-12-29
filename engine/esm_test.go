package engine_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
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

// TestESModuleImportOperands checks that an operator reads the value of an
// imported name in each form the compiler can fuse for a local.
func TestESModuleImportOperands(t *testing.T) {
	const dep = "export let x = 1, y = 2; export const n = 3, s = 's', big = 5n, xs = [10, 20, 30]; export default 40; export function bump() { x++; }"
	const head = "import d, { x, y, n, s, big, xs, bump } from './dep.js'; import * as ns from './dep.js'; let r = 0; "
	for _, c := range []struct{ src, want string }{
		// Two imported operands.
		{"r = [x + y, x - y, x * y, x / y, x % y, x ** y].join()", "3,-1,2,0.5,1,1"},
		{"r = [x & y, x | y, x ^ y, x << y, y >> x, y >>> x].join()", "0,3,3,4,1,1"},
		{"r = [x < y, x <= y, x > y, x >= y].join()", "true,true,false,false"},
		{"r = [x == y, x === x, x != y, x !== x].join()", "false,true,true,false"},
		{"r = [d + y, s + x, big + big, ns.y + x, (x) + (y)].join()", "42,s1,10,3,3"},

		// An imported operand beside a local, a constant or another expression.
		{"let a = 7; r = [a + x, x - a, a < x, x < a, a === x].join()", "8,-6,false,true,false"},
		{"r = [x + 1, 1 + x, 5 - x, y % 2, x < 5, 3 * y].join()", "2,2,4,0,true,6"},
		{"r = [x + xs.length, xs.length - x, x + (y - n)].join()", "4,2,0"},
		{"r = [-x, +x, ~x, !x, typeof x].join()", "-1,1,-2,false,number"},
		{"r = [x && y, x || y, x ?? y, x ? y : n].join()", "2,1,1,2"},
		{"r = [xs[x], xs[x + 1], xs[y - 1]].join()", "20,30,20"},

		// A result stored into a local.
		{"{ let q; q = x + y; r = q; }", "3"},
		{"{ let q; q = 5 - x; r = q; }", "4"},
		{"{ let q; q = xs[y - 1]; r = q; }", "20"},
		{"{ const q = x * n; r = q; }", "3"},
		{"{ let q = 10; q += x; q -= y; q *= n; q **= y; r = q; }", "729"},

		// A test.
		{"if (x < y) r = 1;", "1"},
		{"r = 5; if (x === y) r = 1;", "5"},
		{"while (r < n) r++;", "3"},
		{"for (let i = 0; i < n; i++) r++;", "3"},
		{"for (let i = 0; i <= n; i++) r++;", "4"},
		{"let i; for (i = 0; i < (n); i += 1) r++;", "3"},

		// The binding is live, and constant to its importer.
		{"for (let i = 0; i < x; i++) { r++; if (r < 4) bump(); }", "4"},
		{"r = x + y; bump(); r += x + y;", "7"},
		{"try { x++; } catch (e) { r = e.message; }", "Cannot assign to constant 'x'."},
		{"try { x += y; } catch (e) { r = e.message; }", "Cannot assign to constant 'x'."},
		{"r = (() => x + y)();", "3"},

		// A loop bound that is a local in its dead zone throws.
		{"try { for (let i = 0; i < z; i++) r++; } catch (e) { r = e.message; } let z = 3;", "Cannot access 'z' before initialization."},
	} {
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			ModuleResolver: mapResolver(map[string]string{
				"/dep.js":  dep,
				"/main.js": head + c.src + "\nr = String(r); export { r };",
			}),
		})
		ns, err := s.ImportModule(context.Background(), "/main.js")
		if err != nil {
			t.Errorf("%s: %v", c.src, err)
			continue
		}
		got := s.VM().GetObj(ns.Obj(), s.VM().Atoms.Intern("r"))
		if got.Kind != vm.KindStr || s.VM().Text(got.Str()) != c.want {
			t.Errorf("%s = %s, want %q", c.src, s.Format(got), c.want)
		}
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

// TestESModuleCanceledInDependency checks that ending the context of a run
// while it compiles or awaits a dependency returns the context's own error, and
// that the run leaves none of its modules behind for the next one.
func TestESModuleCanceledInDependency(t *testing.T) {
	for _, c := range []struct{ name, main, dep string }{
		{"static compile", "import { x } from './done.js'; import { y } from './dep.js'; export const z = [x, y].join();", largeSource},
		{"dynamic compile", "import { x } from './done.js'; const { y } = await import('./dep.js'); export const z = [x, y].join();", largeSource},
		{"await in dependency", "import { x } from './done.js'; const { y } = await import('./dep.js'); export const z = [x, y].join();", "await stall(); export const y = 2;"},
		{"await beside dependency", "import { x } from './done.js'; import * as dep from './dep.js'; await stall(); export const z = [x, dep.y].join();", "await stall(); export const y = 2;"},
		{"loop in dependency", "import { x } from './done.js'; import { y } from './dep.js'; export const z = [x, y].join();", "while (true) {}"},
	} {
		for _, want := range []error{context.Canceled, context.DeadlineExceeded} {
			t.Run(c.name+"/"+want.Error(), func(t *testing.T) {
				// The context ends soon after the dependency is loaded.
				files := map[string]string{"/main.js": c.main, "/dep.js": c.dep, "/done.js": "export const x = 1;"}
				ctx, cancel := context.WithCancel(context.Background())
				if want == context.DeadlineExceeded {
					ctx, cancel = context.WithTimeout(context.Background(), 60*time.Millisecond)
				}
				defer cancel()
				resolve := mapResolver(files)
				s := engine.NewSessionWithConfig(engine.SessionConfig{ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
					if want == context.Canceled && specifier == "./dep.js" {
						time.AfterFunc(30*time.Millisecond, cancel)
					}
					return resolve(referrer, specifier)
				}})
				s.SetGlobal("stall", s.NewAsyncFunc("stall", func(ctx context.Context, _ []any) (any, error) {
					<-ctx.Done()
					return nil, ctx.Err()
				}))
				if _, err := s.ImportModule(ctx, "/main.js"); !errors.Is(err, want) {
					t.Fatalf("import = %v, want %v", err, want)
				}

				// The next import evaluates every module again.
				files["/dep.js"] = "export const y = 2;"
				files["/main.js"] = "import { x } from './done.js'; import { y } from './dep.js'; export const z = [x, y].join();"
				ns, err := s.ImportModule(context.Background(), "/main.js")
				if err != nil {
					t.Fatal(err)
				}
				z, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("z"))
				if err != nil || s.Format(z) != `"1,2"` {
					t.Fatalf("z = %s, %v, want 1,2", s.Format(z), err)
				}
			})
		}
	}
}

// TestESModuleCanceledKeepsEarlierModules checks that a canceled import forgets
// only its own modules, and that a module's own error is still the import's.
func TestESModuleCanceledKeepsEarlierModules(t *testing.T) {
	// Load a module that counts its evaluations.
	files := map[string]string{
		"/count.js": "count(); export const x = 1;",
		"/loop.js":  "import './count.js'; while (true) {}",
		"/throw.js": "import './count.js'; throw new RangeError('own error');",
	}
	s := engine.NewSessionWithConfig(engine.SessionConfig{ModuleResolver: mapResolver(files)})
	count := 0
	s.SetGlobal("count", s.RegisterNative("count", func(*vm.Vm, vm.Value, []vm.Value) vm.Res {
		count++
		return vm.Ok(vm.UndefValue())
	}))
	if _, err := s.ImportModule(context.Background(), "/count.js"); err != nil {
		t.Fatal(err)
	}

	// Cancel one that imports it, then import it again.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := s.ImportModule(ctx, "/loop.js"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled import = %v, want context.DeadlineExceeded", err)
	}
	live, stop := context.WithCancel(context.Background())
	defer stop()
	if _, err := s.ImportModule(live, "/throw.js"); err == nil || !strings.Contains(err.Error(), "own error") {
		t.Fatalf("throwing import = %v, want its own error", err)
	}
	if count != 1 {
		t.Errorf("the earlier module ran %d times, want once", count)
	}
}

// TestCanceledWhileCompilingSource checks that ending a run's context stops
// what it compiles at once with the context's own error: a REPL turn, which is
// parsed twice before it compiles, and the body of a dynamic function.
func TestCanceledWhileCompilingSource(t *testing.T) {
	for name, run := range map[string]func(context.Context, *engine.Session) error{
		"EvalContext": func(ctx context.Context, s *engine.Session) error {
			_, err := s.EvalContext(ctx, largeSource)
			return err
		},
		"Function in EvalContext": func(ctx context.Context, s *engine.Session) error {
			_, err := s.EvalContext(ctx, "new Function(large)")
			return err
		},
		"Function in ExecuteProgram": func(ctx context.Context, s *engine.Session) error {
			_, err := s.ExecuteProgram(ctx, "new Function(large);")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			// End the context while the first parse or compile runs.
			s := engine.NewSessionWithConfig(engine.SessionConfig{AllowDynamicFunction: true})
			s.SetGlobal("large", engine.GoToVM(s.VM(), largeSource))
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

// TestResolvePathSpecifierEquivalence checks ResolvePathSpecifier against POSIX
// path.Clean(path.Join(base, specifier)) across relative, absolute, and bare forms.
func TestResolvePathSpecifierEquivalence(t *testing.T) {
	// Exercise clean fast paths and fallback edge cases against reference POSIX cleaning.
	cases := [][2]string{
		{"", "/a/b.js"},
		{"", "/a//b/../c.js"},
		{"", "/"},
		{"/dist/main.js", "./pkg/mod.js"},
		{"/dist/pkg/mod_0.js", "../builtin.js"},
		{"/dist/pkg/mod_0.js", "./std_1.js"},
		{"/dist/pkg/sub/a.js", "../peer/b.js"},
		{"/a.js", "../b.js"},
		{"/a/b/", "./c.js"},
		{"/a/b/c.js", "./"},
		{"/a/b/c.js", "./."},
		{"/a/b/c.js", "./.."},
		{"/a/b/c.js", "./x/../y.js"},
		{"/a/b/c.js", "./x//y.js"},
		{"/a/b/c.js", "./x/"},
		{"/a/b/c.js", "../../d.js"},
		{"/a/b/c.js", "/abs/clean.js"},
		{"/a/b/c.js", "/abs/trailing/"},
		{"/a/b/c.js", "bare-pkg"},
		{"", "./top.js"},
		{"", "../top.js"},
	}
	for _, tc := range cases {
		referrer, spec := tc[0], tc[1]
		got := engine.ResolvePathSpecifier(referrer, spec)
		want := spec
		if strings.HasPrefix(spec, "/") {
			want = path.Clean(spec)
		} else if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
			base := "/"
			if referrer != "" {
				base = path.Dir(referrer)
			}
			want = path.Clean(path.Join(base, spec))
		}
		if got != want {
			t.Errorf("ResolvePathSpecifier(%q, %q) = %q, want %q", referrer, spec, got, want)
		}
	}
}

// TestESModuleResolverDedupAndCustomSemantics checks that already-loaded
// modules skip redundant ModuleResolver reads while preserving extension
// rewrites, per-referrer bare specifiers, mutable function exports, resolver
// replacement, failure rollback, snapshot restore, and MaxHeapBytes checks.
func TestESModuleResolverDedupAndCustomSemantics(t *testing.T) {
	t.Run("SharedPathAndExtensionAlias", func(t *testing.T) {
		// Count every resolver invocation across shared and extensionless imports.
		files := map[string]string{
			"/dist/shared.js": `
				export function add(a, b) { return a + b; }
				export const BASE = 10;
			`,
			"/dist/pkg/a.js": `
				import { add, BASE } from '../shared';
				export const valA = add(BASE, 1);
			`,
			"/dist/pkg/b.js": `
				import { add } from '../shared';
				import { BASE } from '../shared.js';
				export const valB = add(BASE, 2);
			`,
			"/dist/main.js": `
				import { valA } from './pkg/a.js';
				import { valB } from './pkg/b.js';
				import { BASE } from './shared.js';
				export const sum = valA + valB + BASE;
			`,
		}
		reads := make(map[string]int)
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
				id := engine.ResolvePathSpecifier(referrer, specifier)
				if _, ok := files[id]; !ok && !strings.HasSuffix(id, ".js") {
					id += ".js"
				}
				src, ok := files[id]
				if !ok {
					return engine.ModuleSource{}, fmt.Errorf("missing: %s", id)
				}
				reads[id]++
				return engine.ModuleSource{ID: id, Source: src}, nil
			},
		})
		ns, err := s.ImportModule(t.Context(), "/dist/main.js")
		if err != nil {
			t.Fatalf("ImportModule failed: %v", err)
		}
		got, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("sum"))
		if err != nil || got.Kind != vm.KindNum || got.Num != 33 {
			t.Fatalf("sum = %v (err=%v), want 33", got, err)
		}
		for id, count := range reads {
			if count != 1 {
				t.Errorf("resolver read %s %d times, want 1", id, count)
			}
		}
	})

	t.Run("PerReferrerBareSpecifiers", func(t *testing.T) {
		// Resolve the same bare specifier differently per importing directory.
		reads := make(map[string]int)
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
				if specifier == "pkg" {
					if strings.HasPrefix(referrer, "/a/") {
						reads["/a/pkg.js"]++
						return engine.ModuleSource{ID: "/a/pkg.js", Source: "export const v = 1;"}, nil
					}
					reads["/b/pkg.js"]++
					return engine.ModuleSource{ID: "/b/pkg.js", Source: "export const v = 2;"}, nil
				}
				switch engine.ResolvePathSpecifier(referrer, specifier) {
				case "/a/mod.js":
					reads["/a/mod.js"]++
					return engine.ModuleSource{ID: "/a/mod.js", Source: "import { v } from 'pkg'; export async function getA() { return v + (await import('pkg')).v; }"}, nil
				case "/b/mod.js":
					reads["/b/mod.js"]++
					return engine.ModuleSource{ID: "/b/mod.js", Source: "import { v } from 'pkg'; export async function getB() { return v + (await import('pkg')).v; }"}, nil
				case "/main.js":
					reads["/main.js"]++
					return engine.ModuleSource{ID: "/main.js", Source: "import { getA } from './a/mod.js'; import { getB } from './b/mod.js'; export const res = (await getA()) * 10 + (await getB());"}, nil
				}
				return engine.ModuleSource{}, fmt.Errorf("missing %s from %s", specifier, referrer)
			},
		})
		ns, err := s.ImportModule(t.Context(), "/main.js")
		if err != nil {
			t.Fatalf("ImportModule failed: %v", err)
		}
		got, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("res"))
		if err != nil || got.Kind != vm.KindNum || got.Num != 24 {
			t.Fatalf("res = %v (err=%v), want 24", got, err)
		}
		for id, count := range reads {
			if count != 1 {
				t.Errorf("resolver read %s %d times, want 1", id, count)
			}
		}
	})

	t.Run("BareSpecifierIdentityDoesNotHijackOtherReferrer", func(t *testing.T) {
		// Verify a bare specifier returning ID "" (defaulting to "pkg") for one
		// referrer does not hijack another referrer resolving "pkg" differently.
		reads := make(map[string]int)
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
				if specifier == "pkg" {
					if strings.HasPrefix(referrer, "/a/") {
						reads["/a:pkg"]++
						return engine.ModuleSource{ID: "", Source: "export const v = 1;"}, nil
					}
					reads["/b:pkg"]++
					return engine.ModuleSource{ID: "/b/pkg.js", Source: "export const v = 2;"}, nil
				}
				switch engine.ResolvePathSpecifier(referrer, specifier) {
				case "/a/mod.js":
					reads["/a/mod.js"]++
					return engine.ModuleSource{ID: "/a/mod.js", Source: "import { v } from 'pkg'; export async function getA() { return v + (await import('pkg')).v; }"}, nil
				case "/b/mod.js":
					reads["/b/mod.js"]++
					return engine.ModuleSource{ID: "/b/mod.js", Source: "import { v } from 'pkg'; export async function getB() { return v + (await import('pkg')).v; }"}, nil
				case "/main.js":
					reads["/main.js"]++
					return engine.ModuleSource{ID: "/main.js", Source: "import { getA } from './a/mod.js'; import { getB } from './b/mod.js'; export const res = (await getA()) * 10 + (await getB());"}, nil
				}
				return engine.ModuleSource{}, fmt.Errorf("missing %s from %s", specifier, referrer)
			},
		})
		ns, err := s.ImportModule(t.Context(), "/main.js")
		if err != nil {
			t.Fatalf("ImportModule failed: %v", err)
		}
		got, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("res"))
		if err != nil || got.Kind != vm.KindNum || got.Num != 24 {
			t.Fatalf("res = %v (err=%v), want 24", got, err)
		}
		for key, count := range reads {
			if count != 1 {
				t.Errorf("resolver read %s %d times, want 1", key, count)
			}
		}
	})

	t.Run("MutatedExportFunctionLiveBinding", func(t *testing.T) {
		// Verify reassigned export functions still expose live bindings.
		files := map[string]string{
			"/fn.js": `
				export function f() { return 1; }
				export function swap() { f = () => 2; }
			`,
			"/main.js": `
				import { f, swap } from './fn.js';
				const before = f();
				swap();
				const after = f();
				export const out = before * 10 + after;
			`,
		}
		s := engine.NewSessionWithConfig(engine.SessionConfig{ModuleResolver: mapResolver(files)})
		ns, err := s.ImportModule(t.Context(), "/main.js")
		if err != nil {
			t.Fatalf("ImportModule failed: %v", err)
		}
		got, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("out"))
		if err != nil || got.Kind != vm.KindNum || got.Num != 12 {
			t.Fatalf("out = %v (err=%v), want 12", got, err)
		}
	})

	t.Run("FailureRollbackAndSetModuleResolver", func(t *testing.T) {
		// Verify failed imports never poison aliases and SetModuleResolver clears them.
		calls := 0
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
				calls++
				if calls == 1 {
					return engine.ModuleSource{ID: "/bad.js", Source: "throw new Error('boom');"}, nil
				}
				return engine.ModuleSource{ID: "/bad.js", Source: "export const ok = 7;"}, nil
			},
		})
		if _, err := s.ImportModule(t.Context(), "/bad"); err == nil {
			t.Fatal("expected first import to fail")
		}
		ns, err := s.ImportModule(t.Context(), "/bad")
		if err != nil {
			t.Fatalf("retry import failed: %v", err)
		}
		got, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("ok"))
		if err != nil || got.Kind != vm.KindNum || got.Num != 7 {
			t.Fatalf("ok = %v (err=%v), want 7", got, err)
		}
		s.SetModuleResolver(func(_, _ string) (engine.ModuleSource, error) {
			return engine.ModuleSource{ID: "/v2.js", Source: "export const ok = 9;"}, nil
		})
		ns2, err := s.ImportModule(t.Context(), "/bad")
		if err != nil {
			t.Fatalf("import after SetModuleResolver failed: %v", err)
		}
		got2, err := s.VM().Get(ns2.Obj(), s.VM().Atoms.Intern("ok"))
		if err != nil || got2.Kind != vm.KindNum || got2.Num != 9 {
			t.Fatalf("ok after SetModuleResolver = %v (err=%v), want 9", got2, err)
		}
	})

	t.Run("SnapshotRestoreClearsESMCaches", func(t *testing.T) {
		// Verify RestoreSnapshot invalidates esmModules and alias caches.
		reads := 0
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			ModuleResolver: func(referrer, specifier string) (engine.ModuleSource, error) {
				reads++
				return engine.ModuleSource{ID: "/mod.js", Source: "export const v = 42;"}, nil
			},
		})
		snap, err := s.SaveSnapshot()
		if err != nil {
			t.Fatalf("SaveSnapshot failed: %v", err)
		}
		if _, err := s.ImportModule(t.Context(), "/mod"); err != nil {
			t.Fatalf("first import failed: %v", err)
		}
		if _, err := s.ImportModule(t.Context(), "/mod"); err != nil {
			t.Fatalf("cached import failed: %v", err)
		}
		if reads != 1 {
			t.Fatalf("reads before restore = %d, want 1", reads)
		}
		if err := s.RestoreSnapshot(snap); err != nil {
			t.Fatalf("RestoreSnapshot failed: %v", err)
		}
		if _, err := s.ImportModule(t.Context(), "/mod"); err != nil {
			t.Fatalf("post-restore import failed: %v", err)
		}
		if reads != 2 {
			t.Fatalf("reads after restore = %d, want 2", reads)
		}
	})

	t.Run("MaxHeapBytesStillEnforcedInNestedModule", func(t *testing.T) {
		// Verify nested module startup still enforces MaxHeapBytes.
		limit := uint64(512 << 10)
		files := map[string]string{
			"/big.js":  "export const buf = new Uint8Array(1024 * 1024);",
			"/main.js": "import { buf } from './big.js'; export const n = buf.length;",
		}
		s := engine.NewSessionWithConfig(engine.SessionConfig{
			Limits:         vm.Limits{MaxHeapBytes: &limit, Collect: true},
			ModuleResolver: mapResolver(files),
		})
		_, err := s.ImportModule(t.Context(), "/main.js")
		if err == nil || !strings.Contains(err.Error(), "memory limit") {
			t.Fatalf("nested OOM import = %v, want memory limit error", err)
		}
	})
}
