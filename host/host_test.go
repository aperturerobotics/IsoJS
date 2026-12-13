package host

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/providers"
)

// ---------------------------------------------------------------------------
// Helpers

// hostVM returns a VM over a run host with globals and modules.
func hostVM(globals Globals, modules map[string]string) *VM {
	return NewVM(NewRunHost(globals, modules), DefaultLimits(), nil)
}

// hs is a HostString.
func hs(s string) HostString { return NewHostString(s) }

// hText, hNum and hFn build host values.
func hText(s string) HostValue            { return HostValue{Kind: HostText, Str: hs(s)} }
func hNum(n float64) HostValue            { return HostValue{Kind: HostNumber, Num: n} }
func hFn(f *HostFunction) HostValue       { return HostValue{Kind: HostFunc, Func: f} }
func hDur(f *DurableFunction) HostValue   { return HostValue{Kind: HostDurable, Durable: f} }
func hObj(entries ...HostEntry) HostValue { return HostValue{Kind: HostObject, Entries: entries} }

// globalOf defines the host global name and returns it.
func globalOf(t *testing.T, vm *VM, name string) Value {
	t.Helper()
	if !DefineHostGlobal(vm, name) {
		t.Fatalf("no host global %q", name)
	}
	return vm.Globals[vm.Atoms.Intern(name)]
}

// propOf reads key from the object v.
func propOf(t *testing.T, vm *VM, v Value, key string) Value {
	t.Helper()
	id, ok := v.AsObj()
	if !ok {
		t.Fatalf("not an object: %s", vm.FormatValue(v))
	}
	got, err := vm.Get(id, vm.Atoms.Intern(key))
	if err != nil {
		t.Fatalf("get %q: %v", key, err)
	}
	return got
}

// promiseIn returns the payload of the promise v.
func promiseIn(t *testing.T, vm *VM, v Value) *Promise {
	t.Helper()
	id, ok := v.AsObj()
	if !ok {
		t.Fatalf("not a promise: %s", vm.FormatValue(v))
	}
	p := vm.promiseOf(id)
	if p == nil {
		t.Fatalf("not a promise: %s", vm.FormatValue(v))
	}
	return p
}

// messageOf is the message of an error value, or the text of a string.
func messageOf(vm *VM, v Value) string {
	if v.Kind == ValStr {
		return vm.Text(v)
	}
	id, ok := v.AsObj()
	if !ok {
		return vm.FormatValue(v)
	}
	m, _ := vm.Get(id, vm.Names.Message)
	return vm.Text(m)
}

// thrownMessage is the message of what err throws.
func thrownMessage(t *testing.T, vm *VM, err error) string {
	t.Helper()
	var th *Thrown
	if !errors.As(err, &th) {
		t.Fatalf("want a thrown value, got %v", err)
	}
	return messageOf(vm, th.Value)
}

// protoOf returns the prototype of the object v.
func protoOf(vm *VM, v Value) ID {
	id, _ := v.AsObj()
	if o := vm.GetObj(id); o != nil {
		return o.Proto
	}
	return NoID
}

// drive runs the VM's host work, failing the test on error.
func drive(t *testing.T, vm *VM) {
	t.Helper()
	if err := Drive(vm, 2*time.Second); err != nil {
		t.Fatalf("drive: %v", err)
	}
}

// ---------------------------------------------------------------------------
// host.go

func TestSettlementConstructors(t *testing.T) {
	if s := SettlementUndefined(); s.Kind != SettleUndefined || s.Failure != nil || s.Host != nil {
		t.Fatalf("undefined: %+v", s)
	}
	f := FailedFromParts(DiagTypeError, hs("bad"), nil)
	if s := SettlementFailure(f); s.Kind != SettleFailure || s.Failure != f {
		t.Fatalf("failure: %+v", s)
	}
	site := NewCallSite(3, 0)
	if s := SettlementLost("gone", &site); s.Kind != SettleLost || s.Lost != "gone" || s.LostSite != &site {
		t.Fatalf("lost: %+v", s)
	}
	if s := SettlementInterrupted(); s.Kind != SettleInterrupted {
		t.Fatalf("interrupted: %+v", s)
	}
	s := SettlementHost(HostOK(hNum(4)), "f", "owner", &site)
	if s.Kind != SettleHost || s.Host == nil || s.Host.Label != "f" || s.Host.Owner != "owner" || s.Host.Site != &site {
		t.Fatalf("host: %+v", s)
	}
	if r := s.Host.Result.Result(); r.Value.Num != 4 || s.Host.Result.Taken() {
		t.Fatalf("host result: %+v taken=%v", r, s.Host.Result.Taken())
	}
}

func TestFailedParts(t *testing.T) {
	sugg := []HostString{hs("try a"), hs("try b")}
	f := FailedFromParts(DiagRangeError, hs("out of range"), sugg)
	kind, msg, got := f.Parts()
	if kind != DiagRangeError || msg.String() != "out of range" || !reflect.DeepEqual(got, sugg) {
		t.Fatalf("parts: %v %q %v", kind, msg, got)
	}
	d := failedFromDiagnostic(&Diagnostic{Kind: DiagHostError, Message: "m", Suggestions: []string{"s"}})
	if k, m, s := d.Parts(); k != DiagHostError || m.String() != "m" || len(s) != 1 || s[0].String() != "s" {
		t.Fatalf("from diagnostic: %v %q %v", k, m, s)
	}
}

func TestCallee(t *testing.T) {
	named := FnCallee(&HostFunction{Name: "f", Length: 3})
	if named.Kind != CalleeFn || named.Fn == nil {
		t.Fatalf("FnCallee: %+v", named)
	}
	if n, ok := named.Name(); !ok || n != "f" || named.Length() != 3 {
		t.Fatalf("named: %q %v %d", n, ok, named.Length())
	}
	if n, ok := FnCallee(&HostFunction{OwnName: true}).Name(); !ok || n != "" {
		t.Fatalf("own empty name: %q %v", n, ok)
	}
	if _, ok := FnCallee(&HostFunction{}).Name(); ok {
		t.Fatal("an unnamed function is named by where it is")
	}
	d := DurableCallee(&DurableFunction{Name: "d", Length: 2})
	if d.Kind != CalleeDurable || d.Durable == nil {
		t.Fatalf("DurableCallee: %+v", d)
	}
	if _, ok := d.Name(); ok || d.Length() != 0 {
		t.Fatalf("durable callee name/length")
	}
	if (Callee{Kind: CalleeFn}).Length() != 0 {
		t.Fatal("nil Fn has no length")
	}
	if _, ok := (Callee{Kind: CalleeFn}).Name(); ok {
		t.Fatal("nil Fn has no name")
	}
}

func TestDurableData(t *testing.T) {
	var d DurableData
	if d.Get() != nil || d.Take() != nil {
		t.Fatal("empty data")
	}
	v := hNum(7)
	d.Set(&v)
	if got := d.Get(); got == nil || got.Num != 7 {
		t.Fatalf("Get: %v", got)
	}
	if got := d.Take(); got == nil || got.Num != 7 {
		t.Fatalf("Take: %v", got)
	}
	if d.Get() != nil || d.Take() != nil {
		t.Fatal("Take clears the data")
	}
}

func TestArgsOf(t *testing.T) {
	if a := ArgsOf(nil); a.Kind != ArgsNone || a.Len() != 0 || a.List() != nil {
		t.Fatalf("none: %+v", a)
	}
	one := []HostValue{hNum(1)}
	if a := ArgsOf(one); a.Kind != ArgsOne || a.Len() != 1 || a.List()[0].Num != 1 {
		t.Fatalf("one: %+v", a)
	}
	bytes := []HostValue{{Kind: HostBytes, Bytes: []byte{1, 2}}}
	if a := ArgsOf(bytes); a.Kind != ArgsBytes || a.Len() != 1 || string(a.Bytes) != "\x01\x02" {
		t.Fatalf("bytes: %+v", a)
	}
	many := []HostValue{hNum(1), {Kind: HostBytes}}
	if a := ArgsOf(many); a.Kind != ArgsValues || a.Len() != 2 || !reflect.DeepEqual(a.List(), many) {
		t.Fatalf("values: %+v", a)
	}
}

func TestRandomRunID(t *testing.T) {
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id := RandomRunID()
		if !uuid.MatchString(id) {
			t.Fatalf("not a v4 UUID: %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate run id %q", id)
		}
		seen[id] = true
	}
}

func TestGlobalsFind(t *testing.T) {
	g := Globals{{Name: "a", Value: hNum(1)}, {Name: "b", Value: hNum(2)}}
	v, ok := g.Find("b")
	if !ok || v.Num != 2 {
		t.Fatalf("Find b: %v %v", v, ok)
	}
	v.Num = 3
	if g[1].Value.Num != 3 {
		t.Fatal("Find returns a pointer into the globals")
	}
	if v, ok := g.Find("c"); ok || v != nil {
		t.Fatal("Find of a missing global")
	}
	if _, ok := Globals(nil).Find("a"); ok {
		t.Fatal("Find in no globals")
	}
}

func TestNewRunHost(t *testing.T) {
	b := BareRunHost()
	if b == nil || b.Globals != nil || b.Modules != nil || b.Clock != nil {
		t.Fatalf("bare: %+v", b)
	}
	g := Globals{{Name: "x"}}
	m := map[string]string{"mod": "x"}
	h := NewRunHost(g, m)
	if len(h.Globals) != 1 || h.Modules["mod"] != "x" {
		t.Fatalf("new: %+v", h)
	}
}

func TestNowMillis(t *testing.T) {
	var nilHost *RunHost
	before := time.Now().UnixMilli()
	got, err := nilHost.NowMillis()
	if err != nil || got < before || got > time.Now().UnixMilli() {
		t.Fatalf("nil host: %d %v", got, err)
	}
	if got, err := BareRunHost().NowMillis(); err != nil || got < before {
		t.Fatalf("no clock: %d %v", got, err)
	}
	h := &RunHost{Clock: providers.NewFixedClock(1234)}
	if got, err := h.NowMillis(); err != nil || got != 1234 {
		t.Fatalf("fixed: %d %v", got, err)
	}
	h.Clock = providers.DisabledClock{}
	if _, err := h.NowMillis(); err == nil {
		t.Fatal("a disabled clock fails")
	}
}

func TestRunIDAndKey(t *testing.T) {
	h := BareRunHost()
	id := h.RunID()
	if id == "" || h.RunID() != id {
		t.Fatalf("RunID is made once: %q", id)
	}
	if h.Key(5) != id+":5" {
		t.Fatalf("Key: %q", h.Key(5))
	}
	h.SetRunID("run")
	if h.RunID() != "run" || h.Key(0) != "run:0" {
		t.Fatalf("SetRunID: %q %q", h.RunID(), h.Key(0))
	}
	if a, b := h.takeCall(), h.takeCall(); a != 0 || b != 1 {
		t.Fatalf("takeCall: %d %d", a, b)
	}
	c := h.newCall(9, nil, []HostString{hs("raw")})
	if c.Key != "run:9" || c.ID != 9 || len(c.Raw) != 1 {
		t.Fatalf("newCall: %+v", c)
	}
}

func TestEpochWaitingQueued(t *testing.T) {
	vm := hostVM(nil, nil)
	h := vm.Host
	if h.Epoch() != 0 || h.Waiting() || h.Queued() != 0 {
		t.Fatal("fresh host")
	}
	h.NextEpoch()
	h.NextEpoch()
	if h.Epoch() != 2 {
		t.Fatalf("Epoch: %d", h.Epoch())
	}
	h.begin()
	if !h.Waiting() {
		t.Fatal("pending work is waiting")
	}
	p := vm.NewPromise()
	h.finish(p, SettlementUndefined())
	if !h.Waiting() {
		t.Fatal("a ready settlement is waiting")
	}
	if n := Deliver(vm, false, 0); n != 1 || h.Waiting() {
		t.Fatalf("Deliver: %d waiting=%v", n, h.Waiting())
	}
	if pr := vm.promiseOf(p); pr.State != PromiseFulfilled {
		t.Fatalf("delivered promise: %v", pr.State)
	}
	h.post(p, SettlementUndefined())
	if !h.Waiting() || Deliver(vm, true, 0) != 1 {
		t.Fatal("posted settlement")
	}
	h.queued = append(h.queued, queued{})
	if h.Queued() != 1 {
		t.Fatalf("Queued: %d", h.Queued())
	}
}

func TestSettledDetachCancel(t *testing.T) {
	h := BareRunHost()
	d1, d2 := &atomic.Bool{}, &atomic.Bool{}
	h.Calls = []InFlight{{Promise: 1, Detached: d1}, {Promise: 2, Detached: d2}, {Promise: 3}}
	h.Settled(2)
	if len(h.Calls) != 2 || h.Calls[0].Promise == 2 || h.Calls[1].Promise == 2 {
		t.Fatalf("Settled: %+v", h.Calls)
	}
	h.Settled(99)
	if len(h.Calls) != 2 {
		t.Fatal("Settled of an unknown promise")
	}
	call := h.newCall(0, nil, nil)
	if call.Suspending() {
		t.Fatal("not suspending yet")
	}
	h.Detach()
	if !d1.Load() || d2.Load() || !call.Suspending() {
		t.Fatalf("Detach: d1=%v d2=%v suspending=%v", d1.Load(), d2.Load(), call.Suspending())
	}

	var cancelled []float64
	dur := &DurableFunction{Cancel: func(data HostValue, c *DurableCall) {
		cancelled = append(cancelled, data.Num)
		if c == nil || len(c.Args) != 1 {
			t.Errorf("Cancel gets the call: %+v", c)
		}
	}}
	withData := func(n float64) *DurableData {
		d := &DurableData{}
		v := hNum(n)
		d.Set(&v)
		return d
	}
	live, kept := withData(1), withData(2)
	detached := &atomic.Bool{}
	detached.Store(true)
	dcall := &DurableCall{Args: []HostValue{hNum(0)}}
	h2 := BareRunHost()
	h2.Calls = []InFlight{
		{Kind: CallKind{Kind: CallDurable, Data: live, Durable: dur, Call: dcall}},
		{Kind: CallKind{Kind: CallDurable, Data: kept, Durable: dur, Call: dcall}, Detached: detached},
		{Kind: CallKind{Kind: CallDurable, Data: &DurableData{}, Durable: dur, Call: dcall}},
		{Kind: CallKind{Kind: CallDurable, Data: withData(3), Durable: &DurableFunction{}}},
		{Kind: CallKind{Kind: CallDurable, Data: withData(4)}},
		{Kind: CallKind{Kind: CallBlocking}},
		{Kind: CallKind{Kind: CallIdempotent, Data: withData(5), Durable: dur}},
	}
	h2.CancelDurable()
	if !reflect.DeepEqual(cancelled, []float64{1}) {
		t.Fatalf("cancelled: %v", cancelled)
	}
	if h2.Calls != nil || live.Get() != nil || kept.Get() == nil {
		t.Fatalf("CancelDurable state: calls=%v live=%v kept=%v", h2.Calls, live.Get(), kept.Get())
	}
}

func TestHooks(t *testing.T) {
	top := &SnapshotHooks{}
	nested := &SnapshotHooks{}
	prop := &SnapshotHooks{}
	durProp := &SnapshotHooks{}
	h := NewRunHost(Globals{
		{Name: "fetch", Value: hFn(&HostFunction{Snapshot: top, Properties: []HostEntry{
			{Key: "extra", Value: hFn(&HostFunction{Snapshot: prop})},
		}})},
		{Name: "api", Value: hObj(HostEntry{Key: "list", Value: hFn(&HostFunction{Snapshot: nested})})},
		{Name: "dur", Value: hDur(&DurableFunction{Properties: []HostEntry{
			{Key: "sub", Value: hFn(&HostFunction{Snapshot: durProp})},
		}})},
		{Name: "nilfn", Value: HostValue{Kind: HostFunc}},
		{Name: "nildur", Value: HostValue{Kind: HostDurable}},
		{Name: "num", Value: hNum(1)},
	}, nil)
	for owner, want := range map[string]*SnapshotHooks{
		"fetch": top, "fetch.extra": prop, "api.list": nested, "dur.sub": durProp,
	} {
		if got := h.Hooks(owner); got != want {
			t.Errorf("Hooks(%q) = %p, want %p", owner, got, want)
		}
	}
	if h.Hooks("missing") != nil || h.Hooks("dur") != nil || h.Hooks("num") != nil {
		t.Fatal("Hooks of no function")
	}
}

func TestResolve(t *testing.T) {
	fn := &HostFunction{Name: "fn"}
	inner := &HostFunction{}
	dur := &DurableFunction{Properties: []HostEntry{{Key: "f", Value: hFn(inner)}}}
	nsFn := &HostFunction{}
	nsDur := &DurableFunction{}
	ns := &Namespace{Resolve: func(path []HostString) Resolved {
		switch pathLabel(path) {
		case "a.b":
			return Resolved{Function: nsFn}
		case "d":
			return Resolved{Durable: nsDur}
		}
		return Resolved{Missing: FailedFromParts(DiagUncaught, hs("no"), nil)}
	}}
	h := NewRunHost(Globals{
		{Name: "fn", Value: hFn(&HostFunction{Properties: []HostEntry{{Key: "p", Value: hFn(fn)}}})},
		{Name: "obj", Value: hObj(HostEntry{Key: "x", Value: hObj(HostEntry{Key: "y", Value: hFn(fn)})}, HostEntry{Key: "n", Value: hNum(1)})},
		{Name: "dur", Value: hDur(dur)},
		{Name: "ns", Value: HostValue{Kind: HostNamespace, Namespace: ns}},
		{Name: "nons", Value: HostValue{Kind: HostNamespace, Namespace: &Namespace{}}},
		{Name: "nilfn", Value: HostValue{Kind: HostFunc}},
		{Name: "nildur", Value: HostValue{Kind: HostDurable}},
	}, nil)
	path := func(keys ...string) []HostString {
		out := make([]HostString, len(keys))
		for i, k := range keys {
			out[i] = hs(k)
		}
		return out
	}
	for _, tc := range []struct {
		path []HostString
		kind CalleeKind
		fn   *HostFunction
		dur  *DurableFunction
		ok   bool
	}{
		{path("fn", "p"), CalleeFn, fn, nil, true},
		{path("obj", "x", "y"), CalleeFn, fn, nil, true},
		{path("dur"), CalleeDurable, nil, dur, true},
		{path("dur", "f"), CalleeFn, inner, nil, true},
		{path("ns", "a", "b"), CalleeFn, nsFn, nil, true},
		{path("ns", "d"), CalleeDurable, nil, nsDur, true},
		{path("ns", "zzz"), 0, nil, nil, false},
		{path("nons", "a"), 0, nil, nil, false},
		{path("obj"), 0, nil, nil, false},
		{path("obj", "n"), 0, nil, nil, false},
		{path("obj", "n", "deeper"), 0, nil, nil, false},
		{path("obj", "missing"), 0, nil, nil, false},
		{path("nilfn"), 0, nil, nil, false},
		{path("nilfn", "x"), 0, nil, nil, false},
		{path("nildur", "x"), 0, nil, nil, false},
		{path("nope"), 0, nil, nil, false},
		{nil, 0, nil, nil, false},
	} {
		c, ok := h.Resolve(tc.path)
		if ok != tc.ok {
			t.Errorf("Resolve(%s): ok=%v", pathLabel(tc.path), ok)
			continue
		}
		if ok && (c.Kind != tc.kind || c.Fn != tc.fn || c.Durable != tc.dur) {
			t.Errorf("Resolve(%s) = %+v", pathLabel(tc.path), c)
		}
	}
}

func TestInstallAndDefineHostGlobal(t *testing.T) {
	vm := hostVM(Globals{
		{Name: "answer", Value: hNum(42)},
		{Name: "broken", Value: HostValue{Kind: HostNamespace}},
	}, nil)
	atoms := []Atom{vm.Atoms.Intern("require"), vm.Atoms.Intern(ImportGlobal), vm.Atoms.Intern("answer"), vm.Atoms.Intern("absent")}
	Install(vm, atoms)
	if v := vm.Globals[atoms[2]]; v.Kind != ValNum || v.Num != 42 {
		t.Fatalf("answer: %s", vm.FormatValue(v))
	}
	if _, ok := vm.Globals[atoms[3]]; ok {
		t.Fatal("an absent global is not defined")
	}
	for _, a := range atoms[:2] {
		if !vm.IsCallable(vm.Globals[a]) {
			t.Fatalf("%s is a function", vm.Atoms.AtomStr(a))
		}
	}
	if !HasHostGlobal(vm, "answer") || HasHostGlobal(vm, "require") || HasHostGlobal(vm, "absent") {
		t.Fatal("HasHostGlobal")
	}
	if DefineHostGlobal(vm, "absent") {
		t.Fatal("DefineHostGlobal of an absent global")
	}
	if !DefineHostGlobal(vm, "broken") || vm.Globals[vm.Atoms.Intern("broken")].Kind != ValUndef {
		t.Fatal("a global that cannot cross is undefined")
	}
	if vm.Host.partial {
		t.Fatal("globals are never partial")
	}

	// A host global named require wins over the built-in one.
	vm2 := hostVM(Globals{{Name: "require", Value: hNum(1)}}, nil)
	if v := globalOf(t, vm2, "require"); v.Kind != ValNum || v.Num != 1 {
		t.Fatalf("host require: %s", vm2.FormatValue(v))
	}
}

func TestUnhandledHandled(t *testing.T) {
	vm := hostVM(nil, nil)
	Handled(vm, 1) // nothing to drop
	Unhandled(vm, 1, NumValue(1))
	Unhandled(vm, 2, NumValue(2))
	Unhandled(vm, 1, NumValue(3))
	if len(vm.Host.Unhandled) != 3 {
		t.Fatalf("Unhandled: %v", vm.Host.Unhandled)
	}
	Handled(vm, 1)
	if len(vm.Host.Unhandled) != 1 || vm.Host.Unhandled[0].Promise != 2 || vm.Host.Unhandled[0].Reason.Num != 2 {
		t.Fatalf("Handled: %v", vm.Host.Unhandled)
	}
	vm.Fatal = &Diagnostic{Kind: DiagTimeout}
	Unhandled(vm, 3, NumValue(4))
	if len(vm.Host.Unhandled) != 1 {
		t.Fatal("a failed run records no more rejections")
	}
}

func TestInterrupt(t *testing.T) {
	vm := hostVM(nil, nil)
	Interrupt(vm)
	if !vm.Host.Interrupted || vm.Fatal == nil || vm.Fatal.Kind != DiagInterrupted || vm.Fatal.Message != InterruptedMessage {
		t.Fatalf("Interrupt: %v %+v", vm.Host.Interrupted, vm.Fatal)
	}
	vm2 := hostVM(nil, nil)
	first := &Diagnostic{Kind: DiagTimeout, Message: "first"}
	vm2.Fatal = first
	if err := interrupted(vm2); err != first || !vm2.Host.Interrupted {
		t.Fatalf("Interrupt keeps the first failure: %v", err)
	}
}

func TestSettleKinds(t *testing.T) {
	site := NewCallSite(0, 0)
	t.Run("undefined", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementUndefined())
		if pr := vm.promiseOf(p); pr.State != PromiseFulfilled || pr.Result.Kind != ValUndef {
			t.Fatalf("%v %v", pr.State, pr.Result)
		}
	})
	t.Run("nil failure", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, Settlement{Kind: SettleFailure})
		if pr := vm.promiseOf(p); pr.State != PromiseFulfilled {
			t.Fatalf("%v", pr.State)
		}
	})
	t.Run("failure", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		sugg := []HostString{hs("retry")}
		Settle(vm, p, SettlementFailure(FailedFromParts(DiagHostError, hs("it broke"), sugg)))
		pr := vm.promiseOf(p)
		if pr.State != PromiseRejected || messageOf(vm, pr.Result) != "it broke" {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
		id, _ := pr.Result.AsObj()
		o := vm.GetObj(id)
		if o.Kind != KindError || o.Failure == nil || !o.Failure.Host || o.Failure.Kind != DiagHostError {
			t.Fatalf("failure error: %+v", o.Failure)
		}
		if !reflect.DeepEqual(vm.Host.Suggestions[id], sugg) {
			t.Fatalf("suggestions: %v", vm.Host.Suggestions)
		}
		if len(vm.Host.Unhandled) != 1 || vm.Host.Unhandled[0].Promise != p {
			t.Fatalf("unhandled: %v", vm.Host.Unhandled)
		}
	})
	t.Run("failure handled", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		vm.Subscribe(p, Reaction{Kind: ReactionThen, Derived: NoID})
		Settle(vm, p, SettlementFailure(FailedFromParts(DiagHostError, hs("x"), nil)))
		if vm.promiseOf(p).State != PromiseRejected || len(vm.Host.Unhandled) != 0 || vm.Host.Suggestions != nil {
			t.Fatal("a handled rejection is not unhandled")
		}
	})
	t.Run("settled already", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementUndefined())
		Settle(vm, p, SettlementFailure(FailedFromParts(DiagHostError, hs("late"), nil)))
		if vm.promiseOf(p).State != PromiseFulfilled || len(vm.Host.Unhandled) != 0 {
			t.Fatal("a settled promise stays settled")
		}
	})
	t.Run("lost", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementLost("value lost", &site))
		pr := vm.promiseOf(p)
		if pr.State != PromiseRejected || messageOf(vm, pr.Result) != "value lost" {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
		if protoOf(vm, pr.Result) != vm.Realm.ErrorProtos["TypeError"] {
			t.Fatal("lost is a TypeError")
		}
		id, _ := pr.Result.AsObj()
		if f := vm.GetObj(id).Failure; f == nil || !f.HasOffset {
			t.Fatalf("lost is located: %+v", f)
		}
	})
	t.Run("interrupted", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementInterrupted())
		if !vm.Host.Interrupted || vm.Fatal == nil || vm.promiseOf(p).State != PromisePending {
			t.Fatal("interrupted")
		}
	})
	t.Run("host nil", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, Settlement{Kind: SettleHost})
		if vm.promiseOf(p).State != PromiseFulfilled {
			t.Fatal("no outcome fulfills")
		}
	})
	t.Run("host ok", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		s := SettlementHost(HostOK(hObj(HostEntry{Key: "a", Value: hNum(1)})), "f", "", nil)
		Settle(vm, p, s)
		pr := vm.promiseOf(p)
		if pr.State != PromiseFulfilled || propOf(t, vm, pr.Result, "a").Num != 1 || !s.Host.Result.Taken() {
			t.Fatalf("%v %s taken=%v", pr.State, vm.FormatValue(pr.Result), s.Host.Result.Taken())
		}
	})
	t.Run("host owner records result", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementHost(HostOK(hFn(&HostFunction{Name: "g"})), "f", "owner", nil))
		if len(vm.Host.Results) != 1 || vm.Host.Results[0].Owner != "owner" || vm.Host.Results[0].End != 1 {
			t.Fatalf("results: %+v", vm.Host.Results)
		}
	})
	t.Run("host err", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementHost(HostErr(DiagHostError, "denied"), "f", "", &site))
		pr := vm.promiseOf(p)
		if pr.State != PromiseRejected || messageOf(vm, pr.Result) != "denied" {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
		id, _ := pr.Result.AsObj()
		if f := vm.GetObj(id).Failure; f == nil || !f.HasOffset || f.Kind != DiagHostError {
			t.Fatalf("located: %+v", f)
		}
	})
	t.Run("host throw", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementHost(HostThrow(hText("oops")), "f", "", nil))
		pr := vm.promiseOf(p)
		if pr.State != PromiseRejected || pr.Result.Kind != ValStr || vm.Text(pr.Result) != "oops" {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
	})
	t.Run("host throw located", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		thrown := HostValue{Kind: HostLocated, ErrName: "RangeError", Str: hs("too big"),
			Entries: []HostEntry{{Key: "code", Value: hText("E1")}}}
		Settle(vm, p, SettlementHost(HostThrow(thrown), "f", "", &site))
		pr := vm.promiseOf(p)
		if pr.State != PromiseRejected || messageOf(vm, pr.Result) != "too big" ||
			protoOf(vm, pr.Result) != vm.Realm.ErrorProtos["RangeError"] || vm.Text(propOf(t, vm, pr.Result, "code")) != "E1" {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
	})
	t.Run("host throw interrupt", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementHost(HostThrow(HostValue{Kind: HostInterrupt}), "f", "", nil))
		if !vm.Host.Interrupted || vm.Fatal == nil || vm.Fatal.Kind != DiagInterrupted {
			t.Fatal("a thrown interrupt interrupts the run")
		}
	})
	t.Run("host throw uncrossable", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementHost(HostThrow(HostValue{Kind: HostNamespace, Namespace: &Namespace{}}), "f", "", nil))
		if vm.promiseOf(p).State != PromiseRejected {
			t.Fatal("rejected with what conversion threw")
		}
	})
	t.Run("host value uncrossable", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		Settle(vm, p, SettlementHost(HostOK(HostValue{Kind: HostNamespace, Namespace: &Namespace{}}), "f", "", &site))
		pr := vm.promiseOf(p)
		if pr.State != PromiseRejected || !strings.Contains(messageOf(vm, pr.Result), "The result of f produced a namespace") {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
	})
	t.Run("host pending", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		ch := make(chan HostResult, 2)
		inner := make(chan HostResult, 1)
		ch <- HostResult{Pending: inner}
		inner <- HostOK(hText("later"))
		Settle(vm, p, SettlementHost(HostResult{Pending: ch}, "f", "", nil))
		if !vm.Host.Waiting() || len(vm.Host.Calls) != 1 {
			t.Fatal("pending work is in flight")
		}
		drive(t, vm)
		pr := vm.promiseOf(p)
		if pr.State != PromiseFulfilled || vm.Text(pr.Result) != "later" || len(vm.Host.Calls) != 0 {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
	})
	t.Run("host pending closed", func(t *testing.T) {
		vm := hostVM(nil, nil)
		p := vm.NewPromise()
		ch := make(chan HostResult)
		close(ch)
		Settle(vm, p, SettlementHost(HostResult{Pending: ch}, "f", "", nil))
		drive(t, vm)
		if pr := vm.promiseOf(p); pr.State != PromiseFulfilled || pr.Result.Kind != ValUndef {
			t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
		}
	})
}

func TestErrorProto(t *testing.T) {
	vm := hostVM(nil, nil)
	if errorProto(vm, "TypeError") != vm.Realm.ErrorProtos["TypeError"] || errorProto(vm, "Nope") != vm.Realm.ErrorProto {
		t.Fatal("errorProto of standard and unknown names")
	}
	// A global constructor named ...Error lends its prototype.
	ctor := vm.NewNative("MyError", 0, func(*VM, Value, []Value) (Value, error) { return UndefValue(), nil })
	proto := vm.NewObject()
	vm.DefineProp(ctor, vm.Names.Prototype, ObjValue(proto), 0)
	vm.Globals[vm.Atoms.Intern("MyError")] = ObjValue(ctor)
	vm.Globals[vm.Atoms.Intern("Thing")] = ObjValue(ctor)
	if errorProto(vm, "MyError") != proto || errorProto(vm, "Thing") != vm.Realm.ErrorProto {
		t.Fatal("errorProto of a global constructor")
	}
	if thrownOf(errors.New("x")).Kind != ValUndef {
		t.Fatal("thrownOf a plain error")
	}
}

// ---------------------------------------------------------------------------
// host_function.go

func TestHostCallSuspending(t *testing.T) {
	var nilCall *HostCall
	if nilCall.Suspending() || (&HostCall{}).Suspending() {
		t.Fatal("no flag is not suspending")
	}
	flag := &atomic.Bool{}
	c := &HostCall{suspending: flag}
	if c.Suspending() {
		t.Fatal("unset flag")
	}
	flag.Store(true)
	if !c.Suspending() {
		t.Fatal("set flag")
	}
}

func TestHostFunctionIsAsync(t *testing.T) {
	var nilFn *HostFunction
	async := func([]HostValue, *HostCall) HostResult { return HostResult{} }
	if nilFn.IsAsync() || (&HostFunction{Sync: async}).IsAsync() || !(&HostFunction{Async: async}).IsAsync() {
		t.Fatal("IsAsync")
	}
}

// ---------------------------------------------------------------------------
// host_convert.go

func TestToHostPrimitives(t *testing.T) {
	vm := hostVM(nil, nil)
	big7 := big.NewInt(7)
	for _, tc := range []struct {
		in   Value
		want HostValue
	}{
		{UndefValue(), HostValue{Kind: HostUndefined}},
		{NullValue(), HostValue{Kind: HostNull}},
		{BoolValue(true), HostValue{Kind: HostBool, Bool: true}},
		{NumValue(1.5), hNum(1.5)},
		{vm.NewString("héllo"), hText("héllo")},
		{vm.NewBigInt(big7), HostValue{Kind: HostBigInt, Big: big7}},
		{UninitValue(), HostValue{Kind: HostHole}},
		{ObjValue(ID(1 << 30)), HostValue{Kind: HostUndefined}},
	} {
		got, err := ToHost(vm, tc.in, "v")
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ToHost(%s) = %+v, %v", vm.FormatValue(tc.in), got, err)
		}
	}
	if _, err := ToHost(vm, SymValue(SymIterator), "Argument 1 to f"); err == nil ||
		thrownMessage(t, vm, err) != "Argument 1 to f contains a symbol, which cannot be passed to the host." {
		t.Fatalf("symbol: %v", err)
	}
	if _, err := ToHost(vm, BigValue(99), "v"); err == nil {
		t.Fatal("a missing bigint cannot cross")
	}
	nan, err := ToHost(vm, NumValue(math.NaN()), "v")
	if err != nil || !math.IsNaN(nan.Num) {
		t.Fatal("NaN crosses")
	}
	negz, _ := ToHost(vm, NumValue(math.Copysign(0, -1)), "v")
	if negz.Num != 0 || !math.Signbit(negz.Num) {
		t.Fatal("-0 crosses")
	}
}

func TestToHostObjects(t *testing.T) {
	vm := hostVM(nil, nil)
	obj := vm.NewObject()
	vm.DefineProp(obj, vm.Atoms.Intern("a"), NumValue(1), PropDefault)
	vm.DefineProp(obj, vm.Atoms.Intern("hidden"), NumValue(2), PropHidden)
	vm.DefineProp(obj, vm.Atoms.Intern("__proto__"), NumValue(3), PropDefault)
	vm.DefineProp(obj, SymIterator, NumValue(4), PropDefault)
	getter := vm.NewNative("get", 0, func(*VM, Value, []Value) (Value, error) { return NumValue(7), nil })
	vm.DefineAccessor(obj, vm.Atoms.Intern("g"), ObjValue(getter), UndefValue(), PropEnumerable|PropConfigurable)
	vm.DefineAccessor(obj, vm.Atoms.Intern("setOnly"), UndefValue(), ObjValue(getter), PropEnumerable|PropConfigurable)
	arr := vm.NewArray([]Value{NumValue(1), UninitValue(), ObjValue(obj)})

	got, err := ToHost(vm, ObjValue(arr), "v")
	if err != nil {
		t.Fatal(err)
	}
	want := HostValue{Kind: HostArray, Items: []HostValue{
		hNum(1), {Kind: HostHole}, hObj(HostEntry{Key: "a", Value: hNum(1)}, HostEntry{Key: "g", Value: hNum(7)}),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ToHost = %+v", got)
	}

	failing := vm.NewNative("bad", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return UndefValue(), vm.Throw("Error", "getter failed")
	})
	bad := vm.NewObject()
	vm.DefineAccessor(bad, vm.Atoms.Intern("x"), ObjValue(failing), UndefValue(), PropEnumerable)
	if _, err := ToHost(vm, ObjValue(bad), "v"); err == nil || thrownMessage(t, vm, err) != "getter failed" {
		t.Fatalf("a failing getter: %v", err)
	}

	m := NewObj(KindMap, NoID)
	m.Entries = []MapEntry{{Key: vm.NewString("k"), Value: NumValue(1)}}
	s := NewObj(KindSet, NoID)
	s.Entries = []MapEntry{{Key: BoolValue(true)}}
	date := NewObj(KindDate, NoID)
	date.Prim = NumValue(1000)
	re := NewObj(KindRegExp, NoID)
	re.Source, re.Flags = "a+", "g"
	boxed := NewObj(KindBoxed, NoID)
	boxed.Prim = vm.NewString("boxed")
	for _, tc := range []struct {
		o    Obj
		want HostValue
	}{
		{m, HostValue{Kind: HostMap, Pairs: []HostPair{{Key: hText("k"), Value: hNum(1)}}}},
		{s, HostValue{Kind: HostSet, Items: []HostValue{{Kind: HostBool, Bool: true}}}},
		{date, hNum(1000)},
		{re, hText("/a+/g")},
		{boxed, hText("boxed")},
	} {
		got, err := ToHost(vm, ObjValue(vm.Alloc(tc.o)), "v")
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ToHost(kind %d) = %+v, %v", tc.o.Kind, got, err)
		}
	}
	badMap := NewObj(KindMap, NoID)
	badMap.Entries = []MapEntry{{Key: SymValue(SymIterator)}}
	badMapVal := NewObj(KindMap, NoID)
	badMapVal.Entries = []MapEntry{{Key: NumValue(1), Value: SymValue(SymIterator)}}
	badSet := NewObj(KindSet, NoID)
	badSet.Entries = []MapEntry{{Key: SymValue(SymIterator)}}
	badArr := vm.NewArray([]Value{SymValue(SymIterator)})
	for _, v := range []Value{ObjValue(vm.Alloc(badMap)), ObjValue(vm.Alloc(badMapVal)), ObjValue(vm.Alloc(badSet)), ObjValue(badArr)} {
		if _, err := ToHost(vm, v, "v"); err == nil {
			t.Errorf("a symbol inside %s cannot cross", vm.FormatValue(v))
		}
	}
}

func TestToHostBytes(t *testing.T) {
	vm := hostVM(nil, nil)
	buf := NewObj(KindArrayBuffer, NoID)
	buf.Buffer = &ArrayBuffer{Data: []byte{0, 1, 2, 3, 4, 5, 6}, MaxLen: -1}
	bufID := vm.Alloc(buf)
	view := func(kind ObjKind, v TypedArray) Value {
		o := NewObj(kind, NoID)
		o.View = &v
		return ObjValue(vm.Alloc(o))
	}
	detached := NewObj(KindArrayBuffer, NoID)
	detached.Buffer = &ArrayBuffer{Data: []byte{1}, Detached: true}
	detachedID := vm.Alloc(detached)
	for _, tc := range []struct {
		name string
		v    Value
		want []byte
	}{
		{"buffer", ObjValue(bufID), []byte{0, 1, 2, 3, 4, 5, 6}},
		{"detached buffer", ObjValue(detachedID), []byte{}},
		{"uint16 view", view(KindTypedArray, TypedArray{Buffer: bufID, Elem: ElemUint16, Offset: 2, Length: 1}), []byte{2, 3}},
		{"tracking view", view(KindTypedArray, TypedArray{Buffer: bufID, Elem: ElemUint16, Offset: 2, Tracking: true}), []byte{2, 3, 4, 5}},
		{"long view clamps", view(KindTypedArray, TypedArray{Buffer: bufID, Elem: ElemUint32, Offset: 4, Length: 4}), []byte{4, 5, 6}},
		{"data view", view(KindDataView, TypedArray{Buffer: bufID, Offset: 1, Length: 3}), []byte{1, 2, 3}},
		{"offset past end", view(KindDataView, TypedArray{Buffer: bufID, Offset: 99, Length: 1}), []byte{}},
		{"view of detached", view(KindTypedArray, TypedArray{Buffer: detachedID, Elem: ElemUint8, Length: 1}), []byte{}},
		{"no view", ObjValue(vm.Alloc(NewObj(KindTypedArray, NoID))), []byte{}},
		{"uint8array", newUint8Array(vm, []byte("hi")), []byte("hi")},
	} {
		got, err := ToHost(vm, tc.v, "v")
		if err != nil || got.Kind != HostBytes || !reflect.DeepEqual(got.Bytes, tc.want) {
			t.Errorf("%s: %+v %v", tc.name, got, err)
		}
	}
}

func TestToHostErrors(t *testing.T) {
	vm := hostVM(nil, nil)
	cause := vm.NewError("TypeError", "inner")
	e := vm.NewError("RangeError", "outer")
	vm.DefineProp(e, vm.Atoms.Intern("cause"), ObjValue(cause), PropHidden)
	vm.DefineProp(e, vm.Atoms.Intern("code"), vm.NewString("E42"), PropDefault)
	vm.DefineProp(e, vm.Atoms.Intern("stack"), vm.NewString("trace"), PropDefault)
	vm.DefineProp(e, vm.Atoms.Intern("toString"), NumValue(1), PropDefault)
	got, err := ToHost(vm, ObjValue(e), "v")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != HostError || got.ErrName != "RangeError" || got.Str.String() != "outer" {
		t.Fatalf("error: %+v", got)
	}
	if got.Cause == nil || got.Cause.ErrName != "TypeError" || got.Cause.Str.String() != "inner" {
		t.Fatalf("cause: %+v", got.Cause)
	}
	if !reflect.DeepEqual(got.Entries, []HostEntry{{Key: "code", Value: hText("E42")}}) {
		t.Fatalf("fields: %+v", got.Entries)
	}

	named := vm.NewError("Error", "m")
	vm.DefineProp(named, vm.Names.Name, vm.NewString("CustomError"), PropDefault)
	if got, _ := ToHost(vm, ObjValue(named), "v"); got.ErrName != "CustomError" || len(got.Entries) != 0 {
		t.Fatalf("own name: %+v", got)
	}
	orphan := vm.Alloc(NewObj(KindError, NoID))
	if got, _ := ToHost(vm, ObjValue(orphan), "v"); got.ErrName != "Error" || got.Str.String() != "" {
		t.Fatalf("no class: %+v", got)
	}
	badCause := vm.NewError("Error", "m")
	vm.DefineProp(badCause, vm.Atoms.Intern("cause"), SymValue(SymIterator), PropHidden)
	if _, err := ToHost(vm, ObjValue(badCause), "v"); err == nil {
		t.Fatal("a cause that cannot cross")
	}
	badField := vm.NewError("Error", "m")
	vm.DefineProp(badField, vm.Atoms.Intern("x"), SymValue(SymIterator), PropDefault)
	if _, err := ToHost(vm, ObjValue(badField), "v"); err == nil {
		t.Fatal("a field that cannot cross")
	}
}

func TestToHostRefusals(t *testing.T) {
	vm := hostVM(nil, nil)
	native := vm.NewNative("f", 0, nil)
	bound := NewObj(KindBound, NoID)
	bound.Bound = &BoundFn{Target: native}
	for what, id := range map[string]ID{
		"a function":            native,
		"a function ":           vm.Alloc(NewObj(KindFunction, NoID)),
		"a function  ":          vm.Alloc(bound),
		"an un-awaited Promise": vm.NewPromise(),
		"a namespace reference": vm.Alloc(NewObj(KindNamespace, NoID)),
		"a generator":           vm.Alloc(NewObj(KindGenerator, NoID)),
		"a proxy":               vm.Alloc(NewObj(KindProxy, NoID)),
		"a WeakMap":             vm.Alloc(NewObj(KindWeakMap, NoID)),
		"a WeakSet":             vm.Alloc(NewObj(KindWeakSet, NoID)),
	} {
		_, err := ToHost(vm, ObjValue(id), "ctx")
		want := "ctx contains " + strings.TrimSpace(what) + ", which cannot be passed to the host."
		if err == nil || thrownMessage(t, vm, err) != want {
			t.Errorf("%s: %v", what, err)
			continue
		}
		var th *Thrown
		errors.As(err, &th)
		if protoOf(vm, th.Value) != vm.Realm.ErrorProtos["TypeError"] {
			t.Errorf("%s: not a TypeError", what)
		}
	}
}

func TestToHostCycleAndDepth(t *testing.T) {
	vm := hostVM(nil, nil)
	obj := vm.NewObject()
	vm.DefineProp(obj, vm.Atoms.Intern("self"), ObjValue(obj), PropDefault)
	if _, err := ToHost(vm, ObjValue(obj), "v"); err == nil || !strings.Contains(thrownMessage(t, vm, err), "a circular value") {
		t.Fatalf("cycle: %v", err)
	}
	// The same object twice, not nested, is no cycle.
	leaf := vm.NewObject()
	shared := vm.NewArray([]Value{ObjValue(leaf), ObjValue(leaf)})
	if _, err := ToHost(vm, ObjValue(shared), "v"); err != nil {
		t.Fatalf("shared: %v", err)
	}

	vm.Limits.MaxValueDepth = 2
	ok := vm.NewArray([]Value{ObjValue(vm.NewArray(nil))})
	if _, err := ToHost(vm, ObjValue(ok), "v"); err != nil {
		t.Fatalf("within depth: %v", err)
	}
	deep := vm.NewArray([]Value{ObjValue(ok)})
	_, err := ToHost(vm, ObjValue(deep), "v")
	if err == nil || thrownMessage(t, vm, err) != "v exceeds the maximum value depth of 2." {
		t.Fatalf("depth: %v", err)
	}
	var th *Thrown
	errors.As(err, &th)
	if protoOf(vm, th.Value) != vm.Realm.ErrorProtos["RangeError"] {
		t.Fatal("depth is a RangeError")
	}
}

func TestToHostArgsTakesFunctions(t *testing.T) {
	fn := &HostFunction{Name: "f"}
	dur := &DurableFunction{Name: "d"}
	vm := hostVM(Globals{{Name: "f", Value: hFn(fn)}, {Name: "d", Value: hDur(dur)}}, nil)
	f, d := globalOf(t, vm, "f"), globalOf(t, vm, "d")
	got, err := toHostArgs(vm, []Value{f, d, NumValue(1)}, "g", true)
	if err != nil || len(got) != 3 || got[0].Kind != HostFunc || got[0].Func != fn ||
		got[1].Kind != HostDurable || got[1].Durable != dur || got[2].Num != 1 {
		t.Fatalf("takes: %+v %v", got, err)
	}
	if _, err := toHostArgs(vm, []Value{NumValue(1), f}, "g", false); err == nil ||
		thrownMessage(t, vm, err) != "Argument 2 to g contains a function, which cannot be passed to the host." {
		t.Fatalf("without takes: %v", err)
	}
	local := makeFunction(vm, Callee{Kind: CalleeLocal}, "loc", place{})
	if _, err := toHostArgs(vm, []Value{local}, "g", true); err == nil {
		t.Fatal("a local closure never crosses")
	}
}

func TestFromHostPrimitives(t *testing.T) {
	vm := hostVM(nil, nil)
	for _, tc := range []struct {
		in   HostValue
		want Value
	}{
		{HostValue{Kind: HostUndefined}, UndefValue()},
		{HostValue{Kind: HostHole}, UndefValue()},
		{HostValue{Kind: HostNull}, NullValue()},
		{HostValue{Kind: HostBool, Bool: true}, BoolValue(true)},
		{hNum(-3.25), NumValue(-3.25)},
		{HostValue{Kind: HostBigInt}, UndefValue()},
		{HostValue{Kind: HostFunc}, UndefValue()},
		{HostValue{Kind: HostDurable}, UndefValue()},
		{HostValue{Kind: HostValueKind(200)}, UndefValue()},
	} {
		got, err := FromHost(vm, tc.in, "v")
		if err != nil || got != tc.want {
			t.Errorf("FromHost(%+v) = %v, %v", tc.in, got, err)
		}
	}
	if v, _ := FromHost(vm, hNum(math.NaN()), "v"); !math.IsNaN(v.Num) {
		t.Fatal("NaN")
	}
	if v, _ := FromHost(vm, hNum(math.Copysign(0, -1)), "v"); v.Num != 0 || !math.Signbit(v.Num) {
		t.Fatal("-0")
	}
	if v, _ := FromHost(vm, hText("text"), "v"); vm.Text(v) != "text" {
		t.Fatal("text")
	}
	n := new(big.Int).Lsh(big.NewInt(1), 100)
	v, _ := FromHost(vm, HostValue{Kind: HostBigInt, Big: n}, "v")
	if v.Kind != ValBig || vm.BigInts[v.Ref].Int.Cmp(n) != 0 {
		t.Fatal("bigint")
	}
}

func TestRoundTrip(t *testing.T) {
	vm := hostVM(nil, nil)
	for name, hv := range map[string]HostValue{
		"undefined": {Kind: HostUndefined},
		"null":      {Kind: HostNull},
		"false":     {Kind: HostBool},
		"true":      {Kind: HostBool, Bool: true},
		"int":       hNum(42),
		"float":     hNum(-0.5),
		"inf":       hNum(math.Inf(1)),
		"string":    hText("aéU0001F600"),
		"empty":     hText(""),
		"bigint":    {Kind: HostBigInt, Big: big.NewInt(-12345)},
		"array":     {Kind: HostArray, Items: []HostValue{hNum(1), {Kind: HostHole}, hText("x"), {Kind: HostArray, Items: []HostValue{}}}},
		"object": hObj(HostEntry{Key: "a", Value: hNum(1)}, HostEntry{Key: "nested", Value: hObj(
			HostEntry{Key: "list", Value: HostValue{Kind: HostArray, Items: []HostValue{{Kind: HostNull}}}},
		)}),
		"bytes":    {Kind: HostBytes, Bytes: []byte{0, 255, 7}},
		"map":      {Kind: HostMap, Pairs: []HostPair{{Key: hText("k"), Value: hNum(2)}}},
		"set":      {Kind: HostSet, Items: []HostValue{hNum(1), hText("b")}},
		"error":    {Kind: HostError, ErrName: "TypeError", Str: hs("bad"), Entries: []HostEntry{{Key: "code", Value: hNum(5)}}},
		"custom":   {Kind: HostError, ErrName: "CustomError", Str: hs("c"), Entries: []HostEntry{}},
		"caused":   {Kind: HostError, ErrName: "Error", Str: hs("outer"), Entries: []HostEntry{}, Cause: &HostValue{Kind: HostError, ErrName: "RangeError", Str: hs("inner"), Entries: []HostEntry{}}},
		"errcause": {Kind: HostError, ErrName: "Error", Str: hs("o"), Entries: []HostEntry{}, Cause: &HostValue{Kind: HostText, Str: hs("why")}},
	} {
		v, err := FromHost(vm, hv, "v")
		if err != nil {
			t.Errorf("%s: FromHost: %v", name, err)
			continue
		}
		back, err := ToHost(vm, v, "v")
		if err != nil {
			t.Errorf("%s: ToHost: %v", name, err)
			continue
		}
		if !reflect.DeepEqual(back, hv) {
			t.Errorf("%s: round trip: got %+v, want %+v", name, back, hv)
		}
	}
	// NaN and -0 keep their identity.
	for _, n := range []float64{math.NaN(), math.Copysign(0, -1)} {
		v, _ := FromHost(vm, hNum(n), "v")
		back, _ := ToHost(vm, v, "v")
		if !SameValue(NumValue(back.Num), NumValue(n)) {
			t.Errorf("round trip of %v", n)
		}
	}
}

func TestFromHostStructures(t *testing.T) {
	vm := hostVM(nil, nil)
	arr, _ := FromHost(vm, HostValue{Kind: HostArray, Items: []HostValue{hNum(1), {Kind: HostHole}}}, "v")
	id, _ := arr.AsObj()
	if o := vm.GetObj(id); o.Kind != KindArray || o.Proto != vm.Realm.ArrayProto || o.Elems[1].Kind != ValUninit {
		t.Fatalf("array: %+v", o)
	}
	obj, _ := FromHost(vm, hObj(HostEntry{Key: "a", Value: hText("x")}), "v")
	if protoOf(vm, obj) != vm.Realm.ObjectProto || vm.Text(propOf(t, vm, obj, "a")) != "x" {
		t.Fatal("object")
	}
	u8, _ := FromHost(vm, HostValue{Kind: HostBytes, Bytes: []byte{9, 8}}, "v")
	uid, _ := u8.AsObj()
	o := vm.GetObj(uid)
	if o.Kind != KindTypedArray || o.View == nil || o.View.Elem != ElemUint8 || o.View.Length != 2 {
		t.Fatalf("Uint8Array: %+v", o)
	}
	if b := vm.GetObj(o.View.Buffer); b.Kind != KindArrayBuffer || string(b.Buffer.Data) != "	" || b.Buffer.MaxLen != -1 {
		t.Fatalf("backing buffer: %+v", b)
	}
	// With Map, Set, ArrayBuffer and Uint8Array constructors, their prototypes are used.
	protos := map[string]ID{}
	for _, name := range []string{"Map", "Set", "ArrayBuffer", "Uint8Array"} {
		ctor := vm.NewNative(name, 0, nil)
		protos[name] = vm.NewObject()
		vm.DefineProp(ctor, vm.Names.Prototype, ObjValue(protos[name]), 0)
		vm.Globals[vm.Atoms.Intern(name)] = ObjValue(ctor)
	}
	m, _ := FromHost(vm, HostValue{Kind: HostMap}, "v")
	s, _ := FromHost(vm, HostValue{Kind: HostSet}, "v")
	u, _ := FromHost(vm, HostValue{Kind: HostBytes}, "v")
	uo := vm.GetObj(ID(u.Ref))
	if protoOf(vm, m) != protos["Map"] || protoOf(vm, s) != protos["Set"] || uo.Proto != protos["Uint8Array"] ||
		vm.GetObj(uo.View.Buffer).Proto != protos["ArrayBuffer"] {
		t.Fatal("constructor prototypes")
	}
	if vm.Host.partial {
		t.Fatal("FromHost resets partial")
	}
}

func TestFromHostErrors(t *testing.T) {
	vm := hostVM(nil, nil)
	v, err := FromHost(vm, HostValue{Kind: HostError, ErrName: "MyError", Str: hs("msg"),
		Cause: &HostValue{Kind: HostText, Str: hs("because")},
		Entries: []HostEntry{
			{Key: "code", Value: hNum(3)}, {Key: "stack", Value: hText("fake")},
			{Key: "message", Value: hText("other")}, {Key: "constructor", Value: hNum(1)},
		}}, "v")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := v.AsObj()
	o := vm.GetObj(id)
	if o.Kind != KindError || o.Proto != vm.Realm.ErrorProto || o.Failure == nil || o.Failure.Kind != DiagUncaught {
		t.Fatalf("error object: %+v", o)
	}
	if vm.Text(propOf(t, vm, v, "name")) != "MyError" || messageOf(vm, v) != "msg" ||
		vm.Text(propOf(t, vm, v, "cause")) != "because" || propOf(t, vm, v, "code").Num != 3 {
		t.Fatalf("error fields: %s", vm.FormatValue(v))
	}
	if st := propOf(t, vm, v, "stack"); vm.Text(st) == "fake" {
		t.Fatal("stack does not cross")
	}
	if p, _ := o.Own(vm.Names.Constructor); p.Value.Kind != ValUndef {
		t.Fatal("constructor does not cross")
	}
	std, _ := FromHost(vm, HostValue{Kind: HostError, ErrName: "SyntaxError"}, "v")
	sid, _ := std.AsObj()
	if protoOf(vm, std) != vm.Realm.ErrorProtos["SyntaxError"] {
		t.Fatal("standard class")
	}
	if _, own := vm.GetObj(sid).Own(vm.Names.Name); own {
		t.Fatal("a standard error's name is its class's")
	}
	located, _ := FromHost(vm, HostValue{Kind: HostLocated, ErrName: "Odd", Str: hs("m")}, "v")
	if _, own := vm.GetObj(ID(located.Ref)).Own(vm.Names.Name); own {
		t.Fatal("a located error does not name itself")
	}
	bad := HostValue{Kind: HostNamespace, Namespace: &Namespace{}}
	for _, hv := range []HostValue{
		{Kind: HostError, Cause: &bad},
		{Kind: HostError, Entries: []HostEntry{{Key: "x", Value: bad}}},
	} {
		if _, err := FromHost(vm, hv, "v"); err == nil {
			t.Errorf("an error with an uncrossable part: %+v", hv)
		}
	}
}

func TestFromHostFunctions(t *testing.T) {
	vm := hostVM(nil, nil)
	fn := &HostFunction{Name: "", Length: 2, Constructible: true, Properties: []HostEntry{{Key: "version", Value: hNum(3)}}}
	v, err := FromHost(vm, hFn(fn), "the label")
	if err != nil || !vm.IsCallable(v) {
		t.Fatalf("function: %v", err)
	}
	id, _ := v.AsObj()
	if o := vm.GetObj(id); !o.Native.Ctor || o.Native.Name != "the label" || o.Native.Length != 2 {
		t.Fatalf("native: %+v", o.Native)
	}
	if propOf(t, vm, v, "version").Num != 3 {
		t.Fatal("own properties")
	}
	e := vm.Host.Functions[len(vm.Host.Functions)-1]
	if e.Label != "the label" || e.Path != nil || e.Installed || !e.Reclaimable {
		t.Fatalf("entry: %+v", e)
	}
	named, _ := FromHost(vm, hFn(&HostFunction{Name: "own"}), "v")
	if vm.Text(propOf(t, vm, named, "name")) != "own" {
		t.Fatal("own name")
	}
	dur, _ := FromHost(vm, hDur(&DurableFunction{Name: "d", Properties: []HostEntry{{Key: "p", Value: hNum(1)}}}), "v")
	if !vm.IsCallable(dur) || propOf(t, vm, dur, "p").Num != 1 || vm.Host.Functions[len(vm.Host.Functions)-1].Callee.Kind != CalleeDurable {
		t.Fatal("durable")
	}
	if _, err := FromHost(vm, hFn(&HostFunction{Properties: []HostEntry{{Key: "x", Value: HostValue{Kind: HostNamespace, Namespace: &Namespace{}}}}}), "v"); err == nil {
		t.Fatal("an uncrossable property")
	}
	_, err = FromHost(vm, HostValue{Kind: HostNamespace, Namespace: &Namespace{}}, "it")
	if err == nil || thrownMessage(t, vm, err) != "it produced a namespace, which the program cannot hold." {
		t.Fatalf("namespace: %v", err)
	}
	if _, err := FromHost(vm, HostValue{Kind: HostInterrupt}, "v"); err == nil || !vm.Host.Interrupted {
		t.Fatal("interrupt")
	}
}

func TestFromHostDepth(t *testing.T) {
	vm := hostVM(nil, nil)
	vm.Limits.MaxValueDepth = 2
	nest := func(n int) HostValue {
		v := hNum(1)
		for i := 0; i < n; i++ {
			v = HostValue{Kind: HostArray, Items: []HostValue{v}}
		}
		return v
	}
	if _, err := FromHost(vm, nest(2), "v"); err != nil {
		t.Fatalf("within depth: %v", err)
	}
	_, err := FromHost(vm, nest(3), "v")
	if err == nil || thrownMessage(t, vm, err) != "v exceeds the maximum value depth of 2." {
		t.Fatalf("too deep: %v", err)
	}
	for _, hv := range []HostValue{
		hObj(HostEntry{Key: "a", Value: nest(3)}),
		{Kind: HostMap, Pairs: []HostPair{{Key: nest(3)}}},
		{Kind: HostMap, Pairs: []HostPair{{Key: hNum(1), Value: nest(3)}}},
		{Kind: HostSet, Items: []HostValue{nest(3)}},
	} {
		if _, err := FromHost(vm, hv, "v"); err == nil {
			t.Errorf("too deep inside %d", hv.Kind)
		}
	}
}

// ---------------------------------------------------------------------------
// host_call.go

func TestCallSyncHostFunction(t *testing.T) {
	var gotArgs []HostValue
	var gotCall *HostCall
	add := &HostFunction{Length: 2, Sync: func(args []HostValue, call *HostCall) HostResult {
		gotArgs, gotCall = args, call
		return HostOK(hNum(args[0].Num + args[1].Num))
	}}
	vm := hostVM(Globals{{Name: "add", Value: hFn(add)}}, nil)
	vm.Host.SetRunID("r")
	f := globalOf(t, vm, "add")
	if vm.Text(propOf(t, vm, f, "name")) != "add" || propOf(t, vm, f, "length").Num != 2 {
		t.Fatal("name and length")
	}
	e := vm.Host.Functions[0]
	if e.Label != "add" || !e.Installed || e.Reclaimable || pathLabel(e.Path) != "add" {
		t.Fatalf("entry: %+v", e)
	}
	got, err := vm.Call(f, UndefValue(), []Value{NumValue(2), NumValue(3)})
	if err != nil || got.Num != 5 {
		t.Fatalf("call: %v %v", got, err)
	}
	if len(gotArgs) != 2 || gotCall == nil || gotCall.Key != "r:0" || gotCall.ID != 0 || vm.Host.Epoch() != 1 {
		t.Fatalf("call record: %+v epoch=%d", gotCall, vm.Host.Epoch())
	}
	if _, err := vm.Call(f, UndefValue(), []Value{NumValue(1), NumValue(1)}); err != nil || gotCall.Key != "r:1" {
		t.Fatal("call ids increase")
	}
}

func TestCallSyncOutcomes(t *testing.T) {
	body := func(r HostResult) *HostFunction {
		return &HostFunction{Sync: func([]HostValue, *HostCall) HostResult { return r }}
	}
	vm := hostVM(Globals{
		{Name: "fails", Value: hFn(body(HostErr(DiagHostError, "no access")))},
		{Name: "throws", Value: hFn(body(HostThrow(hText("thrown"))))},
		{Name: "located", Value: hFn(body(HostThrow(HostValue{Kind: HostLocated, ErrName: "TypeError", Str: hs("bad arg")})))},
		{Name: "interrupts", Value: hFn(body(HostThrow(HostValue{Kind: HostInterrupt})))},
		{Name: "uncrossable", Value: hFn(body(HostOK(HostValue{Kind: HostNamespace, Namespace: &Namespace{}})))},
		{Name: "panics", Value: hFn(&HostFunction{Sync: func([]HostValue, *HostCall) HostResult { panic("boom") }})},
		{Name: "empty", Value: hFn(&HostFunction{})},
		{Name: "native", Value: hFn(&HostFunction{Native: func(vm *VM, args []Value) (Value, error) {
			return NumValue(float64(len(args))), nil
		}})},
		{Name: "lost", Value: hFn(LostFunction("gone"))},
		{Name: "thenable", Value: hFn(&HostFunction{Thenable: true, Sync: func([]HostValue, *HostCall) HostResult {
			return HostOK(hObj(HostEntry{Key: "ok", Value: HostValue{Kind: HostBool, Bool: true}}))
		}})},
		{Name: "thenprim", Value: hFn(&HostFunction{Thenable: true, Sync: func([]HostValue, *HostCall) HostResult { return HostOK(hNum(1)) }})},
	}, nil)
	call := func(name string, args ...Value) (Value, error) {
		return vm.Call(globalOf(t, vm, name), UndefValue(), args)
	}

	_, err := call("fails")
	if err == nil || thrownMessage(t, vm, err) != "no access" {
		t.Fatalf("fails: %v", err)
	}
	_, err = call("throws")
	if err == nil || thrownMessage(t, vm, err) != "thrown" {
		t.Fatalf("throws: %v", err)
	}
	_, err = call("located")
	var th *Thrown
	if err == nil || !errors.As(err, &th) || protoOf(vm, th.Value) != vm.Realm.ErrorProtos["TypeError"] || messageOf(vm, th.Value) != "bad arg" {
		t.Fatalf("located: %v", err)
	}
	_, err = call("uncrossable")
	if err == nil || !strings.Contains(thrownMessage(t, vm, err), "namespace") {
		t.Fatalf("uncrossable: %v", err)
	}
	_, err = call("panics")
	if err == nil || thrownMessage(t, vm, err) != "The host function panics failed: boom" {
		t.Fatalf("panics: %v", err)
	}
	_, err = call("empty")
	if err == nil || thrownMessage(t, vm, err) != "empty is not a function" {
		t.Fatalf("empty: %v", err)
	}
	if v, err := call("native", NumValue(1), SymValue(SymIterator)); err != nil || v.Num != 2 {
		t.Fatalf("native: %v %v", v, err)
	}
	_, err = call("lost")
	if err == nil || !strings.HasPrefix(thrownMessage(t, vm, err), "The function gone came from the host and was lost") {
		t.Fatalf("lost: %v", err)
	}
	_, err = call("fails", SymValue(SymIterator))
	if err == nil || thrownMessage(t, vm, err) != "Argument 1 to fails contains a symbol, which cannot be passed to the host." {
		t.Fatalf("bad argument: %v", err)
	}

	// A thenable result's then acts on a fulfilled copy.
	res, err := call("thenable")
	if err != nil || protoOf(vm, res) == vm.Realm.ObjectProto || protoOf(vm, res) != promiseLikeProto(vm) {
		t.Fatalf("thenable: %v", err)
	}
	var seen Value
	onFulfilled := vm.NewNative("cb", 1, func(_ *VM, _ Value, args []Value) (Value, error) {
		seen = argAt(args, 0)
		return UndefValue(), nil
	})
	derived, err := vm.Call(propOf(t, vm, res, "then"), res, []Value{ObjValue(onFulfilled)})
	if err != nil || promiseIn(t, vm, derived) == nil {
		t.Fatalf("then: %v", err)
	}
	if err := vm.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if !propOf(t, vm, seen, "ok").Bool || seen.Ref == res.Ref {
		t.Fatalf("then saw %s", vm.FormatValue(seen))
	}
	for _, m := range []string{"catch", "finally"} {
		d, err := vm.Call(propOf(t, vm, res, m), res, []Value{ObjValue(onFulfilled)})
		if err != nil || promiseIn(t, vm, d) == nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if err := vm.RunJobs(); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.Call(propOf(t, vm, res, "then"), NumValue(1), nil); err == nil {
		t.Fatal("then on a non-object")
	}
	if v, err := call("thenprim"); err != nil || v.Num != 1 {
		t.Fatal("a primitive thenable result is as is")
	}

	_, err = call("interrupts")
	if d, ok := err.(*Diagnostic); !ok || d.Kind != DiagInterrupted || !vm.Host.Interrupted {
		t.Fatalf("interrupts: %v", err)
	}
}

func TestLostFunction(t *testing.T) {
	f := LostFunction("")
	if f.Name != "" || !f.OwnName || !strings.Contains(f.Lost, "(anonymous)") {
		t.Fatalf("anonymous: %+v", f)
	}
	if g := LostFunction("fetch"); !strings.Contains(g.Lost, "The function fetch came from the host") {
		t.Fatalf("named: %q", g.Lost)
	}
}

func TestCallLocalAndReclaimed(t *testing.T) {
	vm := hostVM(nil, nil)
	gone := makeFunction(vm, Callee{Kind: CalleeReclaimed}, "api.gone", place{})
	if vm.Text(propOf(t, vm, gone, "name")) != "gone" {
		t.Fatal("named by the label's last part")
	}
	_, err := vm.Call(gone, UndefValue(), nil)
	if err == nil || !strings.Contains(thrownMessage(t, vm, err), "The function api.gone came from the host") {
		t.Fatalf("reclaimed: %v", err)
	}
	local := makeFunction(vm, Callee{Kind: CalleeLocal, Slot: 3}, "loc", place{})
	_, err = vm.Call(local, UndefValue(), nil)
	if err == nil || thrownMessage(t, vm, err) != "loc is not available in this runtime." {
		t.Fatalf("no CallLocal: %v", err)
	}
	vm.Host.CallLocal = func(_ *VM, c Callee, _ Value, args []Value) (Value, error) {
		return NumValue(float64(c.Slot) + float64(len(args))), nil
	}
	if v, err := vm.Call(local, UndefValue(), []Value{NullValue()}); err != nil || v.Num != 4 {
		t.Fatalf("CallLocal: %v %v", v, err)
	}
	// A host native whose binding is gone throws.
	broken := vm.NewNative("x", 0, hostNative)
	if _, err := vm.Call(ObjValue(broken), UndefValue(), nil); err == nil {
		t.Fatal("no binding")
	}
	vm.GetObj(broken).Native.Data = []Value{NumValue(99)}
	if _, err := vm.Call(ObjValue(broken), UndefValue(), nil); err == nil {
		t.Fatal("binding out of range")
	}
}

func TestSnapshotNatives(t *testing.T) {
	got := map[string]bool{}
	for _, n := range SnapshotNatives() {
		if n.Fn == nil {
			t.Fatalf("%s has no body", n.Name)
		}
		got[n.Name] = true
	}
	for _, want := range []string{"require_native", "import_native", "host_native", "promise_like_method"} {
		if !got[want] {
			t.Errorf("missing %s", want)
		}
	}
	if len(got) != 4 {
		t.Fatalf("natives: %v", got)
	}
}

func TestCallAsyncHostFunction(t *testing.T) {
	release := make(chan struct{})
	var suspending atomic.Bool
	slow := &HostFunction{Idempotent: true, Async: func(args []HostValue, call *HostCall) HostResult {
		<-release
		suspending.Store(call.Suspending())
		return HostOK(hText("done " + args[0].Str.String()))
	}}
	vm := hostVM(Globals{
		{Name: "slow", Value: hFn(slow)},
		{Name: "panics", Value: hFn(&HostFunction{Async: func([]HostValue, *HostCall) HostResult { panic("async boom") }})},
		{Name: "fails", Value: hFn(&HostFunction{Async: func([]HostValue, *HostCall) HostResult { return HostErr(DiagHostError, "nope") }})},
		{Name: "blocking", Value: hFn(&HostFunction{Async: func([]HostValue, *HostCall) HostResult { return HostOK(hNum(1)) }})},
	}, nil)
	Launch(vm) // nothing queued
	p, err := vm.Call(globalOf(t, vm, "slow"), UndefValue(), []Value{vm.NewString("x")})
	if err != nil || promiseIn(t, vm, p).State != PromisePending || vm.Host.Queued() != 1 {
		t.Fatalf("queued: %v queued=%d", err, vm.Host.Queued())
	}
	Launch(vm)
	if vm.Host.Queued() != 0 || len(vm.Host.Calls) != 1 || !vm.Host.Waiting() {
		t.Fatal("launched")
	}
	c := vm.Host.Calls[0]
	if c.Kind.Kind != CallIdempotent || c.Label != "slow" || pathLabel(c.Path) != "slow" || c.Detached == nil || len(c.Args) != 1 {
		t.Fatalf("in flight: %+v", c)
	}
	if n := Deliver(vm, true, 5*time.Millisecond); n != 0 {
		t.Fatalf("nothing completes while blocked: %d", n)
	}
	vm.Host.Detach()
	close(release)
	drive(t, vm)
	if pr := promiseIn(t, vm, p); pr.State != PromiseFulfilled || vm.Text(pr.Result) != "done x" || len(vm.Host.Calls) != 0 {
		t.Fatalf("settled: %v %s", pr.State, vm.FormatValue(pr.Result))
	}
	if !suspending.Load() {
		t.Fatal("the call saw the suspend")
	}

	pp, _ := vm.Call(globalOf(t, vm, "panics"), UndefValue(), nil)
	pf, _ := vm.Call(globalOf(t, vm, "fails"), UndefValue(), nil)
	pb, _ := vm.Call(globalOf(t, vm, "blocking"), UndefValue(), nil)
	if vm.Host.Queued() != 3 {
		t.Fatal("three queued")
	}
	Launch(vm)
	for _, c := range vm.Host.Calls {
		if c.Label == "blocking" && c.Kind.Kind != CallBlocking {
			t.Fatalf("blocking kind: %+v", c.Kind)
		}
	}
	drive(t, vm)
	if pr := promiseIn(t, vm, pp); pr.State != PromiseRejected || messageOf(vm, pr.Result) != "The host function panics failed: async boom" {
		t.Fatalf("panic: %v %s", pr.State, vm.FormatValue(pr.Result))
	}
	if pr := promiseIn(t, vm, pf); pr.State != PromiseRejected || messageOf(vm, pr.Result) != "nope" {
		t.Fatalf("fails: %s", vm.FormatValue(pr.Result))
	}
	if pr := promiseIn(t, vm, pb); pr.State != PromiseFulfilled || pr.Result.Num != 1 {
		t.Fatalf("blocking: %s", vm.FormatValue(pr.Result))
	}

	// An argument that cannot cross rejects the promise.
	bad, err := vm.Call(globalOf(t, vm, "blocking"), UndefValue(), []Value{SymValue(SymIterator)})
	if err != nil || promiseIn(t, vm, bad).State != PromiseRejected || vm.Host.Queued() != 0 {
		t.Fatalf("bad argument: %v", err)
	}
	vm.Fatal = &Diagnostic{Kind: DiagTimeout}
	if _, err := vm.Call(globalOf(t, vm, "blocking"), UndefValue(), []Value{SymValue(SymIterator)}); err == nil {
		t.Fatal("after a fatal failure the bad argument throws")
	}
}

func TestSyncPendingWork(t *testing.T) {
	ch := make(chan HostResult, 1)
	vm := hostVM(Globals{{Name: "later", Value: hFn(&HostFunction{Sync: func([]HostValue, *HostCall) HostResult {
		return HostResult{Pending: ch}
	}})}}, nil)
	p, err := vm.Call(globalOf(t, vm, "later"), UndefValue(), nil)
	if err != nil || promiseIn(t, vm, p).State != PromisePending || !vm.Host.Waiting() {
		t.Fatalf("pending: %v", err)
	}
	ch <- HostOK(hNum(9))
	drive(t, vm)
	if pr := promiseIn(t, vm, p); pr.State != PromiseFulfilled || pr.Result.Num != 9 {
		t.Fatalf("settled: %s", vm.FormatValue(pr.Result))
	}
}

func TestTrackWorkPanic(t *testing.T) {
	vm := hostVM(nil, nil)
	p := vm.NewPromise()
	trackWork(vm, p, func() Settlement { panic("work boom") }, &InFlight{Promise: p, Label: "w"})
	drive(t, vm)
	if pr := vm.promiseOf(p); pr.State != PromiseRejected || messageOf(vm, pr.Result) != "The host function w failed: work boom" {
		t.Fatalf("%v %s", pr.State, vm.FormatValue(pr.Result))
	}
}

func TestDrive(t *testing.T) {
	t.Run("idle", func(t *testing.T) {
		if err := Drive(hostVM(nil, nil), 0); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("job error", func(t *testing.T) {
		vm := hostVM(nil, nil)
		boom := errors.New("job failed")
		vm.Jobs = append(vm.Jobs, Job{Reaction: Reaction{Kind: ReactionCallback, Callback: func(*VM, PromiseState, Value) error { return boom }}})
		if err := Drive(vm, 0); err != boom {
			t.Fatalf("Drive: %v", err)
		}
	})
	t.Run("fatal", func(t *testing.T) {
		vm := hostVM(Globals{{Name: "stop", Value: hFn(&HostFunction{Async: func([]HostValue, *HostCall) HostResult {
			return HostThrow(HostValue{Kind: HostInterrupt})
		}})}}, nil)
		if _, err := vm.Call(globalOf(t, vm, "stop"), UndefValue(), nil); err != nil {
			t.Fatal(err)
		}
		err := Drive(vm, 0)
		if d, ok := err.(*Diagnostic); !ok || d.Kind != DiagInterrupted {
			t.Fatalf("Drive: %v", err)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		vm := hostVM(Globals{{Name: "hang", Value: hFn(&HostFunction{Async: func([]HostValue, *HostCall) HostResult {
			<-release
			return HostResult{}
		}})}}, nil)
		if _, err := vm.Call(globalOf(t, vm, "hang"), UndefValue(), nil); err != nil {
			t.Fatal(err)
		}
		err := Drive(vm, 20*time.Millisecond)
		if d, ok := err.(*Diagnostic); !ok || d.Kind != DiagTimeout || vm.Fatal != d {
			t.Fatalf("Drive: %v", err)
		}
	})
	t.Run("chained", func(t *testing.T) {
		// A reaction that queues another host call keeps the drive going.
		vm := hostVM(Globals{{Name: "one", Value: hFn(&HostFunction{Async: func([]HostValue, *HostCall) HostResult {
			return HostOK(hNum(1))
		}})}}, nil)
		one := globalOf(t, vm, "one")
		p1, _ := vm.Call(one, UndefValue(), nil)
		var p2 Value
		vm.Subscribe(ID(p1.Ref), Reaction{Kind: ReactionCallback, Derived: NoID, Callback: func(vm *VM, _ PromiseState, _ Value) error {
			p2, _ = vm.Call(one, UndefValue(), nil)
			return nil
		}})
		drive(t, vm)
		if promiseIn(t, vm, p2).State != PromiseFulfilled {
			t.Fatal("the chained call settled")
		}
	})
}

func TestDurableFunctions(t *testing.T) {
	var cancelled atomic.Int32
	var waitArgs atomic.Int32
	var waitKey atomic.Value
	dur := &DurableFunction{
		Name: "job",
		Start: func(args []HostValue, call *HostCall) HostResult {
			return HostOK(hNum(args[0].Num * 10))
		},
		Wait: func(data HostValue, call *DurableCall) HostResult {
			waitArgs.Store(int32(len(call.Args)))
			waitKey.Store(call.Call.Key)
			return HostOK(hNum(data.Num + 1))
		},
		Cancel: func(HostValue, *DurableCall) { cancelled.Add(1) },
	}
	vm := hostVM(Globals{
		{Name: "job", Value: hDur(dur)},
		{Name: "nostart", Value: hDur(&DurableFunction{})},
		{Name: "nowait", Value: hDur(&DurableFunction{Start: func([]HostValue, *HostCall) HostResult { return HostOK(hText("started")) }})},
		{Name: "startfails", Value: hDur(&DurableFunction{
			Start: func([]HostValue, *HostCall) HostResult { return HostThrow(hText("refused")) },
			Wait:  func(HostValue, *DurableCall) HostResult { t.Error("no wait after a failed start"); return HostResult{} },
		})},
	}, nil)
	vm.Host.SetRunID("run")
	p, err := vm.Call(globalOf(t, vm, "job"), UndefValue(), []Value{NumValue(4)})
	if err != nil || vm.Host.Queued() != 1 {
		t.Fatalf("queued: %v", err)
	}
	Launch(vm)
	if c := vm.Host.Calls[0]; c.Kind.Kind != CallDurable || c.Kind.Data == nil || c.Kind.Durable != dur || c.Kind.Call == nil {
		t.Fatalf("in flight: %+v", c.Kind)
	}
	drive(t, vm)
	if pr := promiseIn(t, vm, p); pr.State != PromiseFulfilled || pr.Result.Num != 41 {
		t.Fatalf("durable: %v %s", pr.State, vm.FormatValue(pr.Result))
	}
	if waitArgs.Load() != 1 || waitKey.Load() != "run:0" || cancelled.Load() != 0 {
		t.Fatalf("wait saw args=%d key=%v", waitArgs.Load(), waitKey.Load())
	}
	for name, check := range map[string]func(*Promise) bool{
		"nostart":    func(pr *Promise) bool { return pr.State == PromiseFulfilled && pr.Result.Kind == ValUndef },
		"nowait":     func(pr *Promise) bool { return pr.State == PromiseFulfilled && vm.Text(pr.Result) == "started" },
		"startfails": func(pr *Promise) bool { return pr.State == PromiseRejected && vm.Text(pr.Result) == "refused" },
	} {
		p, _ := vm.Call(globalOf(t, vm, name), UndefValue(), nil)
		drive(t, vm)
		if pr := promiseIn(t, vm, p); !check(pr) {
			t.Errorf("%s: %v %s", name, pr.State, vm.FormatValue(pr.Result))
		}
	}
}

func TestRestartCall(t *testing.T) {
	var starts atomic.Int32
	var syncKey atomic.Value
	dur := &DurableFunction{
		Start: func([]HostValue, *HostCall) HostResult { starts.Add(1); return HostOK(hNum(0)) },
		Wait:  func(data HostValue, _ *DurableCall) HostResult { return HostOK(hNum(data.Num * 2)) },
	}
	vm := hostVM(Globals{
		{Name: "dur", Value: hDur(dur)},
		{Name: "again", Value: hFn(&HostFunction{Idempotent: true, Async: func(args []HostValue, _ *HostCall) HostResult {
			return HostOK(args[0])
		}})},
		{Name: "sync", Value: hFn(&HostFunction{Sync: func(_ []HostValue, call *HostCall) HostResult {
			syncKey.Store(call.Key)
			return HostOK(hText("sync"))
		}})},
		{Name: "native", Value: hFn(&HostFunction{Native: func(*VM, []Value) (Value, error) { return UndefValue(), nil }})},
	}, nil)
	vm.Host.SetRunID("r")
	data := hNum(21)
	restart := func(path []HostString, start Start, args ...HostValue) Value {
		p := vm.NewPromise()
		RestartCall(vm, Restart{Promise: p, Call: 7, Label: pathLabel(path), Path: path, Args: args, Start: start})
		return ObjValue(p)
	}
	pDur := restart([]HostString{hs("dur")}, Start{Kind: StartWait, Data: &data})
	pAgain := restart([]HostString{hs("again")}, Start{Kind: StartAgain}, hText("echo"))
	pSync := restart([]HostString{hs("sync")}, Start{Kind: StartAgain})
	pNative := restart([]HostString{hs("native")}, Start{})
	pGone := restart([]HostString{hs("gone")}, Start{})
	p := vm.NewPromise()
	RestartCall(vm, Restart{Promise: p, Label: "nopath"})
	pNoPath := ObjValue(p)
	drive(t, vm)

	if pr := promiseIn(t, vm, pDur); pr.State != PromiseFulfilled || pr.Result.Num != 42 || starts.Load() != 0 {
		t.Fatalf("durable wait: %s starts=%d", vm.FormatValue(pr.Result), starts.Load())
	}
	if pr := promiseIn(t, vm, pAgain); vm.Text(pr.Result) != "echo" {
		t.Fatalf("idempotent: %s", vm.FormatValue(pr.Result))
	}
	if pr := promiseIn(t, vm, pSync); vm.Text(pr.Result) != "sync" || syncKey.Load() != "r:7" {
		t.Fatalf("sync: %s key=%v", vm.FormatValue(pr.Result), syncKey.Load())
	}
	for v, label := range map[Value]string{pNative: "native", pGone: "gone", pNoPath: "nopath"} {
		pr := promiseIn(t, vm, v)
		if pr.State != PromiseRejected || messageOf(vm, pr.Result) != label+" is not available in this runtime." {
			t.Errorf("%s: %v %s", label, pr.State, vm.FormatValue(pr.Result))
		}
	}
}

func TestNamespaces(t *testing.T) {
	var lastArgs []HostValue
	list := &HostFunction{Sync: func(args []HostValue, _ *HostCall) HostResult {
		lastArgs = args
		return HostOK(hText("listed"))
	}}
	make := &DurableFunction{Start: func([]HostValue, *HostCall) HostResult { return HostOK(hNum(1)) }}
	again := &HostFunction{Idempotent: true, Async: func([]HostValue, *HostCall) HostResult { return HostOK(hNum(2)) }}
	ns := &Namespace{
		Name: "api",
		Resolve: func(path []HostString) Resolved {
			switch pathLabel(path) {
			case "issues.list":
				return Resolved{Function: list}
			case "make":
				return Resolved{Durable: make}
			case "again":
				return Resolved{Function: again}
			case "boom":
				return Resolved{Function: &HostFunction{Sync: func([]HostValue, *HostCall) HostResult { panic("kaboom") }}}
			case "missing":
				return Resolved{Missing: FailedFromParts(DiagReferenceError, hs("no such endpoint"), nil)}
			}
			return Resolved{}
		},
		Keys: func(path []HostString) ([]HostString, *HostValue) {
			switch pathLabel(path) {
			case "":
				return []HostString{hs("issues"), hs("make")}, nil
			case "bad":
				v := hText("cannot list")
				return nil, &v
			case "worse":
				v := HostValue{Kind: HostNamespace}
				return nil, &v
			}
			return nil, nil
		},
	}
	vm := hostVM(Globals{
		{Name: "api", Value: HostValue{Kind: HostNamespace, Namespace: ns}},
		{Name: "bare", Value: HostValue{Kind: HostNamespace, Namespace: &Namespace{}}},
	}, nil)
	api := globalOf(t, vm, "api")
	root, _ := api.AsObj()
	if !IsNamespaceRef(vm, root) || vm.GetObj(root).Kind != KindNamespace || vm.GetObj(root).Namespace.Path != "api" {
		t.Fatal("namespace reference")
	}
	if IsNamespaceRef(vm, vm.NewObject()) {
		t.Fatal("an object is no namespace reference")
	}
	child := func(id ID, key string) ID {
		v, ok := NamespaceChild(vm, id, key)
		if !ok {
			t.Fatalf("child %q", key)
		}
		cid, _ := v.AsObj()
		return cid
	}
	issues := child(root, "issues")
	listRef := child(issues, "list")
	if vm.GetObj(listRef).Namespace.Path != "api.issues.list" || !IsNamespaceRef(vm, listRef) {
		t.Fatalf("child path: %q", vm.GetObj(listRef).Namespace.Path)
	}
	if _, ok := NamespaceChild(vm, vm.NewObject(), "x"); ok {
		t.Fatal("child of a non-reference")
	}

	v, err := CallNamespace(vm, listRef, []Value{NumValue(5)}, ObjValue(listRef))
	if err != nil || vm.Text(v) != "listed" || len(lastArgs) != 1 || lastArgs[0].Num != 5 {
		t.Fatalf("call: %v %v", v, err)
	}
	_, err = CallNamespace(vm, child(root, "boom"), nil, UndefValue())
	if err == nil || thrownMessage(t, vm, err) != "The host function api.boom failed: kaboom" {
		t.Fatalf("label: %v", err)
	}
	_, err = CallNamespace(vm, child(root, "missing"), nil, UndefValue())
	if err == nil || thrownMessage(t, vm, err) != "no such endpoint" {
		t.Fatalf("missing: %v", err)
	}
	_, err = CallNamespace(vm, child(root, "nothing"), nil, UndefValue())
	if err == nil || thrownMessage(t, vm, err) != "api.nothing is not a function." {
		t.Fatalf("nothing: %v", err)
	}
	plain := vm.NewObject()
	_, err = CallNamespace(vm, plain, nil, ObjValue(plain))
	if err == nil || !strings.HasSuffix(thrownMessage(t, vm, err), " is not a function") {
		t.Fatalf("non-reference: %v", err)
	}

	// Durable and idempotent calls record their path among the globals.
	pm, err := CallNamespace(vm, child(root, "make"), nil, UndefValue())
	if err != nil || vm.Host.Queued() != 1 || pathLabel(vm.Host.queued[0].restart.Path) != "api.make" {
		t.Fatalf("durable: %v", err)
	}
	pa, _ := CallNamespace(vm, child(root, "again"), nil, UndefValue())
	if pathLabel(vm.Host.queued[1].restart.Path) != "api.again" {
		t.Fatal("idempotent path")
	}
	drive(t, vm)
	if promiseIn(t, vm, pm).Result.Num != 1 || promiseIn(t, vm, pa).Result.Num != 2 {
		t.Fatal("namespace async calls settle")
	}

	keys, err := NamespaceKeys(vm, root)
	if err != nil || len(keys) != 2 || keys[0].String() != "issues" {
		t.Fatalf("keys: %v %v", keys, err)
	}
	_, err = NamespaceKeys(vm, child(root, "bad"))
	if err == nil || thrownMessage(t, vm, err) != "cannot list" {
		t.Fatalf("keys throw: %v", err)
	}
	if _, err := NamespaceKeys(vm, child(root, "worse")); err == nil {
		t.Fatal("keys throw what cannot cross")
	}
	if _, err := NamespaceKeys(vm, plain); err == nil || thrownMessage(t, vm, err) != "Not a namespace reference." {
		t.Fatalf("keys of a non-reference: %v", err)
	}
	bare := globalOf(t, vm, "bare")
	bid, _ := bare.AsObj()
	if keys, err := NamespaceKeys(vm, bid); keys != nil || err != nil {
		t.Fatal("no Keys lists nothing")
	}
	_, err = CallNamespace(vm, bid, nil, bare)
	if err == nil || thrownMessage(t, vm, err) != "The namespace bare is not available." {
		t.Fatalf("no Resolve: %v", err)
	}
	ghost, _ := nsRef(vm, nsPath{root: vm.Atoms.Intern("ghost")}).AsObj()
	if _, err := NamespaceKeys(vm, ghost); err == nil || thrownMessage(t, vm, err) != "The namespace ghost is not available." {
		t.Fatalf("ghost keys: %v", err)
	}
	if _, err := CallNamespace(vm, ghost, nil, UndefValue()); err == nil {
		t.Fatal("ghost call")
	}
}

func TestRequire(t *testing.T) {
	readFile := &HostFunction{Sync: func([]HostValue, *HostCall) HostResult { return HostOK(hText("data")) }}
	vm := hostVM(Globals{
		{Name: "fs", Value: hObj(
			HostEntry{Key: "readFile", Value: hFn(readFile)},
			HostEntry{Key: "promises", Value: hObj(HostEntry{Key: "readFile", Value: hFn(readFile)})},
		)},
		{Name: "lodashGlobal", Value: hObj(HostEntry{Key: "chunk", Value: hNum(1)})},
	}, map[string]string{"lodash": "lodashGlobal", "phantom": "nowhere"})
	require := globalOf(t, vm, "require")
	req := func(spec string) (Value, error) { return vm.Call(require, UndefValue(), []Value{vm.NewString(spec)}) }

	fs, err := req("fs")
	if err != nil || !vm.IsCallable(propOf(t, vm, fs, "readFile")) {
		t.Fatalf("fs: %v", err)
	}
	if again, _ := req("node:fs"); again != fs {
		t.Fatal("node:fs is the same module")
	}
	if p, err := req("fs/promises"); err != nil || !vm.IsCallable(propOf(t, vm, p, "readFile")) {
		t.Fatalf("fs/promises: %v", err)
	}
	if l, err := req("lodash"); err != nil || propOf(t, vm, l, "chunk").Num != 1 {
		t.Fatalf("custom module: %v", err)
	}
	for spec, want := range map[string]string{
		"left-pad":   `Cannot import "left-pad": packages can't be installed here.`,
		"phantom":    `Cannot import "phantom": packages can't be installed here.`,
		"./local":    `Cannot import "./local": local files can't be imported.`,
		"/abs":       `Cannot import "/abs": local files can't be imported.`,
		"file:x":     `Cannot import "file:x": local files can't be imported.`,
		"http":       `Cannot import "http": this runtime doesn't provide it.`,
		"node:http":  `Cannot import "node:http": this runtime doesn't provide it.`,
		"bun":        `Cannot import "bun": this runtime doesn't provide it.`,
		"bun:sqlite": `Cannot import "bun:sqlite": this runtime doesn't provide it.`,
		"std:path":   `Cannot import "std:path": this runtime doesn't provide it.`,
		"std:":       `Cannot import "std:": packages can't be installed here.`,
		"zlib/inner": `Cannot import "zlib/inner": this runtime doesn't provide it.`,
		"url":        `Cannot import "url": this runtime doesn't provide it.`,
		"util":       `Cannot import "util": this runtime doesn't provide it.`,
		"buffer":     `Cannot import "buffer": this runtime doesn't provide it.`,
	} {
		_, err := req(spec)
		if err == nil || thrownMessage(t, vm, err) != want {
			t.Errorf("require(%q): %v", spec, err)
		}
	}
	if _, err := vm.Call(require, UndefValue(), nil); err == nil || thrownMessage(t, vm, err) != "require expects a module name string." {
		t.Fatalf("no argument: %v", err)
	}
	if _, err := vm.Call(require, UndefValue(), []Value{NumValue(1)}); err == nil {
		t.Fatal("a non-string name")
	}

	// Node's aliases gather the globals that provide them.
	vm.Globals[vm.Atoms.Intern("URL")] = NumValue(1)
	vm.Globals[vm.Atoms.Intern("TextEncoder")] = NumValue(2)
	vm.Globals[vm.Atoms.Intern("atob")] = NumValue(3)
	vm.Globals[vm.Atoms.Intern("btoa")] = NumValue(4)
	for spec, keys := range map[string][]string{"url": {"URL"}, "util": {"TextEncoder"}, "buffer": {"atob", "btoa"}} {
		m, err := req(spec)
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		o := vm.GetObj(ID(m.Ref))
		if len(o.Props) != len(keys) || o.Proto != NoID {
			t.Errorf("%s: %s", spec, vm.FormatValue(m))
		}
		for _, k := range keys {
			if propOf(t, vm, m, k).Kind != ValNum {
				t.Errorf("%s.%s", spec, k)
			}
		}
	}

	// fs/promises needs an fs object with promises.
	vm2 := hostVM(Globals{{Name: "fs", Value: hNum(1)}}, nil)
	if _, err := vm2.Call(globalOf(t, vm2, "require"), UndefValue(), []Value{vm2.NewString("fs/promises")}); err == nil {
		t.Fatal("fs/promises without an fs object")
	}
	vm3 := hostVM(Globals{{Name: "fs", Value: hObj()}}, nil)
	if _, err := vm3.Call(globalOf(t, vm3, "require"), UndefValue(), []Value{vm3.NewString("fs/promises")}); err == nil {
		t.Fatal("fs/promises without promises")
	}
	vm4 := hostVM(Globals{{Name: "fs", Value: hNum(1)}}, nil)
	fsObj := vm4.NewObject()
	failing := vm4.NewNative("get", 0, func(vm *VM, _ Value, _ []Value) (Value, error) { return UndefValue(), vm.Throw("Error", "getter") })
	vm4.DefineAccessor(fsObj, vm4.Atoms.Intern("promises"), ObjValue(failing), UndefValue(), PropEnumerable)
	vm4.Globals[vm4.Atoms.Intern("fs")] = ObjValue(fsObj)
	if _, err := vm4.Call(globalOf(t, vm4, "require"), UndefValue(), []Value{vm4.NewString("fs/promises")}); err == nil || thrownMessage(t, vm4, err) != "getter" {
		t.Fatalf("fs/promises getter: %v", err)
	}
}

func TestImport(t *testing.T) {
	vm := hostVM(Globals{
		{Name: "fs", Value: hObj(HostEntry{Key: "readFile", Value: hNum(1)}, HostEntry{Key: "sep", Value: hText("/")})},
	}, nil)
	imp := globalOf(t, vm, ImportGlobal)
	call := func(args ...Value) (Value, error) { return vm.Call(imp, UndefValue(), args) }
	spec := vm.NewString("node:fs")

	def, err := call(spec)
	if err != nil || propOf(t, vm, def, "sep").Kind != ValStr {
		t.Fatalf("default: %v", err)
	}
	if d2, _ := call(spec, NumValue(ImportDefault)); d2 != def {
		t.Fatal("explicit default")
	}
	ns, err := call(spec, NumValue(ImportNamespace))
	if err != nil || propOf(t, vm, ns, "readFile").Num != 1 || propOf(t, vm, ns, "default") != def || protoOf(vm, ns) != NoID {
		t.Fatalf("namespace: %v %s", err, vm.FormatValue(ns))
	}
	if ns2, _ := call(vm.NewString("fs"), NumValue(ImportNamespace)); ns2 != ns {
		t.Fatal("namespaces are made once")
	}
	if v, err := call(spec, NumValue(ImportNamed), vm.NewString("sep")); err != nil || vm.Text(v) != "/" {
		t.Fatalf("named: %v", err)
	}
	if v, err := call(spec, NumValue(ImportNamed)); err != nil || v.Kind != ValUndef {
		t.Fatal("named without a name")
	}
	_, err = call(spec, NumValue(ImportNamed), vm.NewString("nope"))
	var th *Thrown
	if err == nil || !errors.As(err, &th) || messageOf(vm, th.Value) != `"node:fs" has no export named "nope".` ||
		protoOf(vm, th.Value) != vm.Realm.ErrorProtos["SyntaxError"] {
		t.Fatalf("missing export: %v", err)
	}
	if v, err := call(spec, NumValue(ImportEffect)); err != nil || v.Kind != ValUndef {
		t.Fatal("effect")
	}
	dyn, err := call(spec, NumValue(ImportDynamic))
	if pr := promiseIn(t, vm, dyn); err != nil || pr.State != PromiseFulfilled || pr.Result != ns {
		t.Fatalf("dynamic: %v", err)
	}

	bad := vm.NewString("left-pad")
	for _, kind := range []float64{ImportDefault, ImportNamespace, ImportNamed, ImportEffect} {
		if _, err := call(bad, NumValue(kind), vm.NewString("x")); err == nil {
			t.Errorf("kind %v of an unknown module", kind)
		}
	}
	rej, err := call(bad, NumValue(ImportDynamic))
	if pr := promiseIn(t, vm, rej); err != nil || pr.State != PromiseRejected ||
		messageOf(vm, pr.Result) != `Cannot import "left-pad": packages can't be installed here.` {
		t.Fatalf("dynamic unknown: %v", err)
	}
	if len(vm.Host.Unhandled) != 1 {
		t.Fatal("an unhandled dynamic import failure is recorded")
	}
	// A non-string specifier is shown, and no arguments load "".
	if _, err := call(NumValue(5)); err == nil || !strings.Contains(thrownMessage(t, vm, err), `"5"`) {
		t.Fatalf("number specifier: %v", err)
	}
	if _, err := call(); err == nil {
		t.Fatal("no specifier")
	}

	// A namespace's accessor is read when it is made.
	vm2 := hostVM(nil, nil)
	mod := vm2.NewObject()
	getter := vm2.NewNative("get", 0, func(*VM, Value, []Value) (Value, error) { return NumValue(8), nil })
	vm2.DefineAccessor(mod, vm2.Atoms.Intern("lazy"), ObjValue(getter), UndefValue(), PropEnumerable)
	vm2.DefineProp(mod, vm2.Atoms.Intern("hidden"), NumValue(1), PropHidden)
	vm2.Globals[vm2.Atoms.Intern("mod")] = ObjValue(mod)
	ns2, err := vm2.Call(globalOf(t, vm2, ImportGlobal), UndefValue(), []Value{vm2.NewString("mod"), NumValue(ImportNamespace)})
	if err != nil || propOf(t, vm2, ns2, "lazy").Num != 8 || propOf(t, vm2, ns2, "hidden").Kind != ValUndef {
		t.Fatalf("accessor namespace: %v", err)
	}
	failing := vm2.NewNative("bad", 0, func(vm *VM, _ Value, _ []Value) (Value, error) { return UndefValue(), vm.Throw("Error", "lazy failed") })
	mod2 := vm2.NewObject()
	vm2.DefineAccessor(mod2, vm2.Atoms.Intern("lazy"), ObjValue(failing), UndefValue(), PropEnumerable)
	vm2.Globals[vm2.Atoms.Intern("mod2")] = ObjValue(mod2)
	if _, err := vm2.Call(globalOf(t, vm2, ImportGlobal), UndefValue(), []Value{vm2.NewString("mod2"), NumValue(ImportNamespace)}); err == nil {
		t.Fatal("a failing accessor")
	}
}

// TestDeliverWaitsPastStaleSignal verifies that a waiting Deliver call does
// not return early when a prior non-waiting Deliver left a buffered signal.
func TestDeliverWaitsPastStaleSignal(t *testing.T) {
	vm := hostVM(nil, nil)
	p1 := vm.NewPromise()
	vm.Host.begin()
	vm.Host.finish(p1, SettlementUndefined())
	// Draining without waiting leaves the buffered signal token unread.
	if n := Deliver(vm, false, 0); n != 1 {
		t.Fatalf("first non-waiting deliver: got %d, want 1", n)
	}

	p2 := vm.NewPromise()
	vm.Host.begin()
	go func() {
		time.Sleep(15 * time.Millisecond)
		vm.Host.finish(p2, SettlementUndefined())
	}()
	if n := Deliver(vm, true, time.Second); n != 1 {
		t.Fatalf("waiting deliver after stale signal: got %d, want 1", n)
	}
	if pr := promiseIn(t, vm, ObjValue(p2)); pr.State != PromiseFulfilled {
		t.Fatalf("second promise state: got %v, want fulfilled", pr.State)
	}
}
