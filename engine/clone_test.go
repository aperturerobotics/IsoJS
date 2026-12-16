package engine

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

// describeVM renders the state built-in installation leaves in v: every
// atom's text, every object with its properties and native payload, the
// globals, the realm and the heap meter's debt. Host functions are named by
// their code, so two closures from one literal compare equal.
func describeVM(v *vm.Vm) string {
	// Write the atoms, then each object, then the global and realm tables.
	var b strings.Builder
	for a, sid := range v.Atoms.AtomStrs {
		fmt.Fprintf(&b, "atom %d %q\n", a, v.Text(sid))
	}
	for i := range v.Heap.Len() {
		o := v.Heap.Get(vm.Id(i))
		fmt.Fprintf(&b, "obj %d kind=%d proto=%d flags=%d contained=%v items=%v\n", i, o.Kind, o.Proto, o.Flags, o.Contained, o.Items)
		for j := range o.Props.List {
			p := &o.Props.List[j]
			fmt.Fprintf(&b, "  prop %d flags=%d value=%+v get=%v set=%v\n", p.Key, p.Flags, p.Value, v.Heap.Getter(p), v.Heap.Setter(p))
		}
		if nd := o.Native(); nd != nil {
			fmt.Fprintf(&b, "  native %q len=%d data=%+v borrows=%v host=%s fn=%s\n", nd.Name, nd.Length, nd.Data, nd.BorrowsArgs, funcName(nd.Host), funcName(nd.Fn))
		}
	}
	for _, a := range slices.Sorted(maps.Keys(v.GlobalMap)) {
		fmt.Fprintf(&b, "global %d %+v\n", a, v.GlobalMap[a])
	}
	fmt.Fprintf(&b, "globals %v %v\nrealm %+v\nnames %+v\n", v.GlobalNames, v.Globals, v.Realm, v.Names)
	if v.HeapMeter != nil {
		fmt.Fprintf(&b, "debt %d\n", v.HeapMeter.Debt)
	}
	return b.String()
}

// firstDiff returns the first line where a and b differ, or "" when equal.
func firstDiff(a, b string) string {
	// Compare line by line, then by line count.
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(al), len(bl)) {
		if al[i] != bl[i] {
			return fmt.Sprintf("line %d:\n%s\n%s", i, al[i], bl[i])
		}
	}
	if len(al) != len(bl) {
		return fmt.Sprintf("%d lines against %d", len(al), len(bl))
	}
	return ""
}

// funcName names the code of a function value, or "nil".
func funcName(f any) string {
	rv := reflect.ValueOf(f)
	if rv.IsNil() {
		return "nil"
	}
	return runtime.FuncForPC(rv.Pointer()).Name()
}

// TestCloneMatchesInstall checks that a session VM cloned from the template
// holds the state installing the built-ins into a new VM gives, metered and
// not, so cloning is invisible to scripts and to the heap limit.
func TestCloneMatchesInstall(t *testing.T) {
	limit := uint64(64 << 20)
	for _, limits := range []vm.Limits{{}, {MaxHeapBytes: &limit}} {
		installed := vm.New(vm.RunHost{}, limits, vm.NewStrings())
		InstallBuiltins(installed, io.Discard)
		cloned := NewBuiltinsVM(limits, io.Discard, nil)
		if d := firstDiff(describeVM(installed), describeVM(cloned)); d != "" {
			t.Fatalf("limits %+v: installed and cloned differ: %s", limits, d)
		}
	}
}

// TestCloneIsolation checks that sessions cloned from one template share no
// state: a script that rewrites built-ins, adds properties past the
// template's list capacities, deletes from indexed tables and keeps console
// counters changes neither the template nor a later session, and sessions
// run concurrently without a race.
func TestCloneIsolation(t *testing.T) {
	// Record the template, then rewrite everything a script can reach in one
	// session.
	before := describeVM(builtinsTemplate())
	var out1 bytes.Buffer
	s1 := NewSessionWithConfig(SessionConfig{Stdout: &out1})
	_, err := s1.Eval(`
		Array.prototype.extra = 1
		for (let i = 0; i < 40; i++) { Object.prototype["p" + i] = i; Math["m" + i] = i }
		delete Array.prototype.map
		delete String.prototype.slice
		Math.max = () => 99
		Object.defineProperty(Map.prototype, "size", { get() { return -1 } })
		Object.defineProperty(Array.prototype, "ga", { get() { return 7 }, configurable: true })
		console.count("a"); console.count("a"); console.group("g")
		Array.fromAsync([1])
		class C extends Error {}
		new C("x").message + [1, 2].join() + new Map([[1, 2]]).size + 10n
	`)
	if err != nil {
		t.Fatal(err)
	}
	if d := firstDiff(before, describeVM(builtinsTemplate())); d != "" {
		t.Fatalf("running a session changed the template: %s", d)
	}

	// A later session sees the pristine built-ins and a fresh console.
	var out2 bytes.Buffer
	s2 := NewSessionWithConfig(SessionConfig{Stdout: &out2})
	val, err := s2.Eval(`console.count("a"); [typeof Array.prototype.extra, typeof Object.prototype.p3, typeof Math.m39, typeof [].map, typeof "".slice, Math.max(1, 2), new Map([[1, 2]]).size, typeof [].ga].join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s2.Format(val), "undefined,undefined,undefined,function,function,2,1,undefined"; !strings.Contains(got, want) {
		t.Fatalf("second session saw %s, want %s", got, want)
	}
	if got := out2.String(); got != "a: 1\n" {
		t.Fatalf("second session's console wrote %q, want %q", got, "a: 1\n")
	}
	if !strings.Contains(out1.String(), "a: 2") {
		t.Fatalf("first session's console wrote %q", out1.String())
	}

	// Concurrent sessions each get their own copy.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out bytes.Buffer
			s := NewSessionWithConfig(SessionConfig{Stdout: &out})
			if _, err := s.Eval(fmt.Sprintf(`Array.prototype.k = %d; for (let j = 0; j < 20; j++) Object.prototype["q" + j] = j; Object.defineProperty(Array.prototype, "g", { get() { return this.k } }); console.log([].g)`, i)); err != nil {
				t.Error(err)
			}
			if got := out.String(); got != fmt.Sprintf("%d\n", i) {
				t.Errorf("session %d wrote %q", i, got)
			}
		}()
	}
	wg.Wait()
	if d := firstDiff(before, describeVM(builtinsTemplate())); d != "" {
		t.Fatalf("concurrent sessions changed the template: %s", d)
	}
}

// TestCloneModulesOwnCache checks that each VM made from the builtins
// template caches its own modules: an object one VM's require built must
// never come back from another VM's require, where its id names some other
// object.
func TestCloneModulesOwnCache(t *testing.T) {
	// Require url in a VM that allocated past the template first, then in
	// a second VM, and check the second sees its own URL constructor.
	a := NewBuiltinsVM(vm.Limits{}, io.Discard, nil)
	for range 100 {
		a.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
	}
	b := NewBuiltinsVM(vm.Limits{}, io.Discard, nil)
	for _, v := range []*vm.Vm{a, b} {
		r := v.Call(v.GetGlobal("require"), vm.UndefValue(), []vm.Value{v.StrVal("url")})
		if r.IsErr || r.Value.Kind != vm.KindObj || int(r.Value.Obj()) >= v.Heap.Len() {
			t.Fatalf("require(url) = %+v with %d objects", r, v.Heap.Len())
		}
		if got := v.GetObj(r.Value.Obj(), v.Atoms.Intern("URL")); got != v.GetGlobal("URL") {
			t.Fatalf("require(url).URL = %+v, want the global URL %+v", got, v.GetGlobal("URL"))
		}
	}
}
