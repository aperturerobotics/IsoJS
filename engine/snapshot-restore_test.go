package engine_test

import (
	"context"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// evalText runs src in s and returns its formatted result.
func evalText(t *testing.T, s *engine.Session, src string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	val, err := s.ExecuteProgram(ctx, src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return s.Format(val)
}

// newEnvSession returns a session with an empty object in the global __env.
func newEnvSession(cfg engine.SessionConfig) *engine.Session {
	s := engine.NewSessionWithConfig(cfg)
	s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
	return s
}

// TestRestoreKeepsValues checks that a restored session reads the same values
// as the one that was saved.
func TestRestoreKeepsValues(t *testing.T) {
	for _, tc := range []struct{ name, set, read, want string }{
		{"negative zero", `__env.v = -0`, `String(Object.is(__env.v, -0))`, `"true"`},
		{"smallest int64", `__env.v = -(2n ** 63n)`, `String(__env.v)`, `"-9223372036854775808"`},
		{
			"wide BigInt keys", `__env.v = new Map([[2n ** 80n, "a"], [2n ** 90n, "b"]]); __env.s = new Set([2n ** 100n])`,
			`[__env.v.get(2n ** 80n), __env.v.get(2n ** 90n), __env.v.size, __env.s.has(2n ** 100n)].join()`, `"a,b,2,true"`,
		},
		{
			"symbols", `__env.k = Symbol("size"); __env.f = Symbol.for("shared"); __env.v = { [__env.k]: 1, size: 2 }`,
			`[__env.v[__env.k], __env.v.size, Object.keys(__env.v).join("/"), typeof __env.k, __env.k.description,
				Symbol.for("shared") === __env.f, Symbol.keyFor(__env.f), Symbol("size") === __env.k].join()`,
			`"1,2,size,symbol,size,true,shared,false"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s1 := newEnvSession(engine.SessionConfig{DefineGlobalThis: true})
			evalText(t, s1, tc.set)
			blob, err := s1.SaveSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			s2 := newEnvSession(engine.SessionConfig{DefineGlobalThis: true})
			if err := s2.RestoreSnapshot(blob); err != nil {
				t.Fatal(err)
			}

			// The saved session shows that the read itself is right.
			for which, s := range map[string]*engine.Session{"saved": s1, "restored": s2} {
				if got := evalText(t, s, tc.read); got != tc.want {
					t.Errorf("%s session reads %s, want %s", which, got, tc.want)
				}
			}
		})
	}
}

// TestRestoreForgetsModules checks that a session loads its modules again after
// a restore, which replaced the heap that held their exports.
func TestRestoreForgetsModules(t *testing.T) {
	// load reads a value from an ES module and one from a required module.
	s := newEnvSession(engine.SessionConfig{ModuleResolver: mapResolver(map[string]string{"/a.js": `export const n = 7`})})
	load := func(when string) {
		ns, err := s.ImportModule(context.Background(), "/a.js")
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		n, err := s.VM().Get(ns.Obj(), s.VM().Atoms.Intern("n"))
		if err != nil || n.Kind != vm.KindNum || n.Num != 7 {
			t.Errorf("%s: the module's n is %+v, %v, want 7", when, n, err)
		}
		if got := evalText(t, s, `String(require("url").URL === URL)`); got != `"true"` {
			t.Errorf("%s: the required URL is the global one: %s, want true", when, got)
		}
	}

	// Load the modules, restore a snapshot from before that, and fill the slots
	// the exports held.
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	load("before the restore")
	if err := s.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	evalText(t, s, `__env.fill = Array.from({ length: 500 }, (_, i) => ({ i })); 0`)
	load("after the restore")
}

// TestRestoreDropsOldHostCall checks that a host call which ends after a
// restore does not settle a promise of the restored program.
func TestRestoreDropsOldHostCall(t *testing.T) {
	// Give the session a host call that ends when its channel closes.
	s := newEnvSession(engine.SessionConfig{})
	first, second := make(chan struct{}), make(chan struct{})
	calls := []chan struct{}{first, second}
	s.SetGlobal("wait", s.NewAsyncRawFunc("wait", func(_ context.Context, _ *vm.Vm, _ vm.Value, args []vm.Value) func() func(*vm.Vm) (vm.Value, vm.Value, bool) {
		n := vm.Arg(args, 0)
		return func() func(*vm.Vm) (vm.Value, vm.Value, bool) {
			<-calls[int(n.Num)]
			return func(*vm.Vm) (vm.Value, vm.Value, bool) { return n, vm.UndefValue(), false }
		}
	}))
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Start a call, restore, and start another from the same heap state, so its
	// promise takes the same slot.
	evalText(t, s, `wait(0); 0`)
	if err := s.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	close(first)
	time.AfterFunc(100*time.Millisecond, func() { close(second) })
	if got := evalText(t, s, `wait(1)`); got != "1" {
		t.Errorf("the second call gave %s, want its own result 1", got)
	}
}

// TestRestoreKeepsResolvers checks that a promise's saved resolve and reject
// functions still settle it as they should, also when the session holds other
// functions in their slots, and that only the first call has an effect.
func TestRestoreKeepsResolvers(t *testing.T) {
	// Save a pending promise whose functions are kept, and one already settled.
	s1 := newEnvSession(engine.SessionConfig{})
	evalText(t, s1, `const make = k => __env[k] = new Promise((res, rej) => { __env[k + "Res"] = res; __env[k + "Rej"] = rej });
		make("a"); make("b"); make("c"); __env.cRes("early"); 0`)
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// Restore into a new session, and into one whose heap has shifted.
	fresh, used := newEnvSession(engine.SessionConfig{}), newEnvSession(engine.SessionConfig{})
	evalText(t, used, `const f = () => 1; for (let i = 0; i < 5; i++) __env[i] = new Promise((res, rej) => { __env["r" + i] = [res, rej] }); 0`)
	for which, s := range map[string]*engine.Session{"fresh": fresh, "used": used} {
		if err := s.RestoreSnapshot(blob); err != nil {
			t.Fatal(err)
		}
		got := evalText(t, s, `__env.aRej("no"); __env.aRes("late"); __env.bRes("yes"); __env.cRej("late");
			Promise.allSettled([__env.a, __env.b, __env.c]).then(rs => rs.map(r => r.status + ":" + (r.reason ?? r.value)).join())`)
		if want := `"rejected:no,fulfilled:yes,fulfilled:early"`; got != want {
			t.Errorf("%s session settles %s, want %s", which, got, want)
		}
	}
}

// TestRestoreLostFunction checks that calling a function the restoring session
// has no code for throws an error the program can catch.
func TestRestoreLostFunction(t *testing.T) {
	s1 := newEnvSession(engine.SessionConfig{})
	s1.SetGlobal("lost", s1.RegisterNative("lostHostFunction", func(*vm.Vm, vm.Value, []vm.Value) vm.Res { return vm.Ok(vm.UndefValue()) }))
	blob, err := s1.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	s2 := newEnvSession(engine.SessionConfig{})
	if err := s2.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	if got, want := evalText(t, s2, `let r = "ran"; try { lost() } catch (e) { r = e.name } r`), `"Error"`; got != want {
		t.Errorf("the lost function gives %s, want %s", got, want)
	}
}
