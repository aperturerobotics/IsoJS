package host

import (
	"math"
	"strings"
	"testing"
)

// stackProgram is the program the stack tests run frames over.
const stackProgram = "function foo() {\n  throw x;\n}\nfoo();\n"

// offsetOf returns the byte offset of needle in stackProgram.
func offsetOf(t *testing.T, needle string) uint32 {
	t.Helper()
	i := strings.Index(stackProgram, needle)
	if i < 0 {
		t.Fatalf("%q not in program", needle)
	}
	return uint32(i)
}

// namedFunction allocates a function object whose name property is name.
func namedFunction(vm *VM, proto *FuncProto, name string) ID {
	o := NewObj(KindFunction, vm.Realm.FunctionProto)
	o.Closure = &Closure{Proto: proto}
	id := vm.Alloc(o)
	vm.DefineProp(id, vm.Names.Name, vm.NewString(name), PropConfigurable)
	return id
}

// syncStackVM returns a VM inside foo, called from the program body.
func syncStackVM(t *testing.T) (*VM, uint32) {
	vm := newTestVM()
	vm.Code = stackProgram
	call, throw := offsetOf(t, "foo();"), offsetOf(t, "throw")
	main := &FuncProto{IsProgram: true, Meta: &ProtoMeta{Pos: []uint32{0, call}}}
	foo := &FuncProto{Name: vm.Atoms.Intern("foo"), Meta: &ProtoMeta{Pos: []uint32{throw}}}
	vm.Protos = []*FuncProto{main, foo}
	vm.Frames = []Frame{
		{Kind: FrameCode, Proto: main, Callee: NoID, PC: 2},
		{Kind: FrameCode, Proto: foo, Callee: namedFunction(vm, foo, "foo"), PC: 1},
	}
	return vm, throw
}

func TestSameValue(t *testing.T) {
	negZero := math.Copysign(0, -1)
	cases := []struct {
		a, b Value
		want bool
	}{
		{NumValue(0), NumValue(negZero), false},
		{NumValue(math.NaN()), NumValue(math.NaN()), true},
		{NumValue(1.5), NumValue(1.5), true},
		{StrValue(1), StrValue(1), true},
		{StrValue(1), StrValue(2), false},
		{ObjValue(3), ObjValue(3), true},
		{UndefValue(), UndefValue(), true},
		{UndefValue(), NullValue(), false},
		{BoolValue(true), BoolValue(false), false},
	}
	for i, c := range cases {
		if got := SameValue(c.a, c.b); got != c.want {
			t.Fatalf("case %d: got %v", i, got)
		}
	}
}

func TestLineColWithOffset(t *testing.T) {
	cases := []struct {
		code             string
		offset, lineOff  uint32
		wantLine, wantCo uint32
	}{
		{"abc", 0, 0, 1, 1},
		{"ab\ncd", 4, 0, 2, 2},
		{"ab\r\ncd", 5, 0, 2, 2},
		{"a\rb", 2, 0, 2, 1},
		{"a\u2028b", 4, 0, 2, 1},
		{"\U0001F600x", 4, 0, 1, 3},
		{"é", 2, 0, 1, 2},
		{"a\nb\nc", 4, 1, 2, 1},
		{"a\nb", 0, 2, 1, 1},
		{"abc", 99, 0, 1, 4},
	}
	for _, c := range cases {
		line, col := LineColWithOffset(c.code, c.offset, c.lineOff)
		if line != c.wantLine || col != c.wantCo {
			t.Fatalf("%q@%d: got %d:%d want %d:%d", c.code, c.offset, line, col, c.wantLine, c.wantCo)
		}
	}
}

func TestStackTraceSync(t *testing.T) {
	vm, throw := syncStackVM(t)
	want := "\n    at foo (main.js:2:3)\n    at main.js:4:1"
	if got := vm.StackTrace(); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	// A failure at the innermost frame's site stands for it.
	if got := vm.StackTraceAt(&throw, 0); got != want {
		t.Fatalf("at top: %q", got)
	}
	// A failure elsewhere is the only line.
	other := uint32(0)
	if got := vm.StackTraceAt(&other, 0); got != "\n    at main.js:1:1" {
		t.Fatalf("elsewhere: %q", got)
	}
}

func TestStackTraceSkipsImplicitAndNative(t *testing.T) {
	vm, _ := syncStackVM(t)
	implicit := &FuncProto{Implicit: true, Meta: &ProtoMeta{Pos: []uint32{0}}}
	vm.Frames = append(vm.Frames,
		Frame{Kind: FrameCode, Proto: implicit, Callee: NoID, PC: 1},
		Frame{Kind: FrameNative, Callee: NoID, Name: "push"},
	)
	want := "\n    at foo (main.js:2:3)\n    at main.js:4:1"
	if got := vm.StackTrace(); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestStackTraceLimitAndNames(t *testing.T) {
	vm, _ := syncStackVM(t)
	foo := vm.Frames[1].Proto
	long := strings.Repeat("a", 150) + "\n" + strings.Repeat("b", 150)
	callee := namedFunction(vm, foo, long)
	for i := 0; i < StackLimit+3; i++ {
		vm.Frames = append(vm.Frames, Frame{Kind: FrameCode, Proto: foo, Callee: callee, PC: 1})
	}
	trace := vm.StackTrace()
	lines := strings.Split(strings.TrimPrefix(trace, "\n"), "\n")
	if len(lines) != StackLimit {
		t.Fatalf("lines: %d", len(lines))
	}
	wantName := strings.Repeat("a", 150) + " " + strings.Repeat("b", 49)
	if lines[0] != "    at "+wantName+" (main.js:2:3)" {
		t.Fatalf("name line: %q", lines[0])
	}
	// An empty name is anonymous.
	anon := namedFunction(vm, foo, "")
	vm.Frames = []Frame{{Kind: FrameCode, Proto: foo, Callee: anon, PC: 1}}
	if got := vm.StackTrace(); got != "\n    at <anonymous> (main.js:2:3)" {
		t.Fatalf("anonymous: %q", got)
	}
}

func TestStackTraceAsync(t *testing.T) {
	vm := newTestVM()
	vm.Code = "async function outer() {\n  await inner();\n}\nasync function inner() {\n  throw x;\n}\n"
	awaitAt := uint32(strings.Index(vm.Code, "await"))
	throwAt := uint32(strings.Index(vm.Code, "throw"))
	outer := &FuncProto{Name: vm.Atoms.Intern("outer"), IsAsync: true, Meta: &ProtoMeta{Pos: []uint32{awaitAt, awaitAt}}}
	inner := &FuncProto{Name: vm.Atoms.Intern("inner"), IsAsync: true, Meta: &ProtoMeta{Pos: []uint32{throwAt}}}

	// outer (coroutine 0) awaits the promise of inner (coroutine 1), which runs.
	outerPromise, innerPromise := vm.NewPromise(), vm.NewPromise()
	vm.GetObj(innerPromise).Promise.Reactions = []Reaction{
		{Kind: ReactionThen, Derived: NoID},
		{Kind: ReactionAwait, Coroutine: 0, Derived: NoID},
	}
	vm.Coroutines = []Coroutine{
		{Promise: outerPromise, Async: true, Saved: &SavedCoroutine{
			Frames: []Frame{{Kind: FrameAsync, Proto: outer, Callee: namedFunction(vm, outer, "outer"), PC: 2}},
		}},
		{Promise: innerPromise, Async: true, Running: true},
	}
	vm.Frames = []Frame{{Kind: FrameAsync, Proto: inner, Callee: namedFunction(vm, inner, "inner"), PC: 1, Coroutine: 1}}
	want := "\n    at inner (main.js:5:3)\n    at async outer (main.js:2:3)"
	if got := vm.StackTrace(); got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	// A host call settling innerPromise starts at the frame awaiting it.
	vm.Frames = nil
	vm.Coroutines[0].Saved.Frames[0].PC = 2
	settledAt := awaitAt
	got := vm.StackTraceSettled(&settledAt, 0, innerPromise)
	if got != "\n    at outer (main.js:2:3)" {
		t.Fatalf("settled: %q", got)
	}

	// An awaiting cycle stops at the hop bound.
	vm.GetObj(outerPromise).Promise.Reactions = []Reaction{{Kind: ReactionAwait, Coroutine: 0, Derived: NoID}}
	vm.Frames = []Frame{{Kind: FrameAsync, Proto: inner, Callee: NoID, PC: 1, Coroutine: 1}}
	lines := strings.Count(vm.StackTrace(), "\n")
	if lines != StackLimit {
		t.Fatalf("cycle lines: %d", lines)
	}
}

func TestProgramSpanHidesHostLines(t *testing.T) {
	vm, _ := syncStackVM(t)
	vm.ProgramSpan = &TextSpan{Start: 0, End: uint32(strings.Index(stackProgram, "foo();"))}
	if got := vm.StackTrace(); got != "\n    at foo (main.js:2:3)" {
		t.Fatalf("got %q", got)
	}
}

func TestAddStackAndFixStack(t *testing.T) {
	vm := newTestVM()
	id := vm.NewError("TypeError", "boom")
	vm.DefineProp(id, vm.Names.Name, vm.NewString("MyError"), PropHidden)
	vm.AddStack(id, "\n    at main.js:1:1")
	p, ok := vm.GetObj(id).Own(vm.Names.Stack)
	if !ok || !p.Flags.Has(PropPendingStack) || p.Flags.Has(PropEnumerable) {
		t.Fatalf("stack property: %+v", p)
	}
	v := vm.FixStack(id, vm.Names.Stack)
	if vm.Text(v) != "MyError: boom\n    at main.js:1:1" {
		t.Fatalf("fixed: %q", vm.Text(v))
	}
	p, _ = vm.GetObj(id).Own(vm.Names.Stack)
	if p.Flags.Has(PropPendingStack) || vm.Text(p.Value) != vm.Text(v) {
		t.Fatal("FixStack stores the text and clears pending")
	}

	// A getter name reads as undefined, so the default name shows.
	other := vm.Alloc(NewObj(KindError, NoID))
	vm.DefineAccessor(other, vm.Names.Name, vm.NewString("x"), UndefValue(), PropConfigurable)
	if got := vm.ErrorToString(other); got != "Error" {
		t.Fatalf("getter name: %q", got)
	}
	if got := vm.FixStack(other, vm.Names.Stack); got.Kind != ValUndef {
		t.Fatal("no stack property reads undefined")
	}
	if got := vm.HostFailureStack("RangeError", "", nil, 0); got != "RangeError" {
		t.Fatalf("host failure: %q", got)
	}
}

func TestStackAtHandlerAndCaught(t *testing.T) {
	vm, _ := syncStackVM(t)
	id := vm.NewError("Error", "host")
	vm.AddStack(id, "")
	vm.StackAtHandler(id)
	if p, _ := vm.GetObj(id).Own(vm.Names.Stack); p.Value.Kind != ValUndef {
		t.Fatal("lines left to the handler")
	}
	vm.StackCaught(ObjValue(id), 0)
	if p, _ := vm.GetObj(id).Own(vm.Names.Stack); vm.Text(p.Value) != "\n    at main.js:4:1" {
		t.Fatalf("caught: %q", vm.Text(p.Value))
	}
}

func TestSeeThrownAndTakeThrown(t *testing.T) {
	vm, throw := syncStackVM(t)
	vm.SeeThrown(NumValue(7))
	th := vm.LastThrown
	if th == nil || !th.HasSite || th.Site.Offset() != throw || th.Trace != "\n    at foo (main.js:2:3)\n    at main.js:4:1" {
		t.Fatalf("seen: %+v", th)
	}
	// Seeing it again keeps where it was first thrown.
	vm.Frames = vm.Frames[:1]
	vm.SeeThrown(NumValue(7))
	if vm.LastThrown != th {
		t.Fatal("rethrow keeps the record")
	}
	if vm.TakeThrown(NumValue(8)) != nil || vm.LastThrown == nil {
		t.Fatal("another value takes nothing")
	}
	if vm.TakeThrown(NumValue(7)) != th || vm.LastThrown != nil {
		t.Fatal("take returns and clears")
	}

	// An error with no failure info gets its stack lines located.
	vm2, _ := syncStackVM(t)
	id := vm2.NewError("Error", "x")
	vm2.AddStack(id, "")
	vm2.SeeThrown(ObjValue(id))
	if p, _ := vm2.GetObj(id).Own(vm2.Names.Stack); vm2.Text(p.Value) != "\n    at foo (main.js:2:3)\n    at main.js:4:1" {
		t.Fatalf("located: %q", vm2.Text(p.Value))
	}
	if vm2.LastThrown.Trace != "" {
		t.Fatal("errors carry their own stack")
	}
}

func TestRejectedAtLocatesFailure(t *testing.T) {
	vm, throw := syncStackVM(t)
	p := vm.NewPromise()
	id := vm.NewError("Error", "late")
	vm.GetObj(id).Failure = &ErrorInfo{}
	vm.AddStack(id, "")
	site := NewCallSite(throw, 0)
	th := vm.RejectedAt(p, ObjValue(id), &site)
	f := vm.GetObj(id).Failure
	if !f.HasOffset || f.Offset != throw || !f.HasTrace || f.Trace == "" {
		t.Fatalf("failure: %+v", f)
	}
	if th == nil || !th.HasSite || th.Site.Offset() != throw || !SameValue(th.Value, ObjValue(id)) {
		t.Fatalf("thrown: %+v", th)
	}
}

func TestSourceInfoModules(t *testing.T) {
	vm := newTestVM()
	vm.Code, vm.LineOffset = "main\ncode", 0
	vm.Loaded = []ModuleSource{{Name: "lib.js", Code: "a\nbb\nccc", LineOffset: 1}}
	if name, code, off := vm.sourceInfo(0); name != "main.js" || code != vm.Code || off != 0 {
		t.Fatalf("program: %s %q %d", name, code, off)
	}
	if name, code, off := vm.sourceInfo(1); name != "lib.js" || code != "a\nbb\nccc" || off != 1 {
		t.Fatalf("module: %s %q %d", name, code, off)
	}
	if name, _, _ := vm.sourceInfo(2); name != "main.js" {
		t.Fatalf("unknown source falls back to the program: %s", name)
	}
	if got := vm.StackLine(5, "f", 1); got != "\n    at f (lib.js:2:1)" {
		t.Fatalf("module line: %q", got)
	}

	// A module frame shows even when the program span excludes its offset.
	mod := &FuncProto{Name: vm.Atoms.Intern("g"), SourceTag: 2, Meta: &ProtoMeta{Pos: []uint32{5}}}
	if mod.Source() != 1 {
		t.Fatalf("source: %d", mod.Source())
	}
	vm.ProgramSpan = &TextSpan{Start: 0, End: 0}
	vm.Frames = []Frame{{Kind: FrameCode, Proto: mod, Callee: namedFunction(vm, mod, "g"), PC: 1}}
	if got := vm.StackTrace(); got != "\n    at g (lib.js:2:1)" {
		t.Fatalf("module frame: %q", got)
	}
	site, ok := vm.CallLocation()
	if !ok || site.Offset() != 5 || site.Source() != 1 {
		t.Fatalf("module call location: %+v %v", site, ok)
	}
}

func TestPosAtAndProgramSpan(t *testing.T) {
	p := &FuncProto{Meta: &ProtoMeta{Pos: []uint32{7, 9}}}
	for _, at := range []int{-1, 2, 100} {
		if _, ok := posAt(p, at); ok {
			t.Fatalf("posAt(%d) out of range", at)
		}
	}
	if _, ok := posAt(nil, 0); ok {
		t.Fatal("nil proto")
	}
	if _, ok := posAt(&FuncProto{}, 0); ok {
		t.Fatal("no metadata")
	}
	if pos, ok := posAt(p, 1); !ok || pos != 9 {
		t.Fatalf("posAt(1) = %d %v", pos, ok)
	}

	vm, throw := syncStackVM(t)
	if !vm.inProgram(0) || !vm.inProgram(1<<20) {
		t.Fatal("no span: everything is the program's")
	}
	vm.ProgramSpan = &TextSpan{Start: 2, End: 5}
	for off, want := range map[uint32]bool{1: false, 2: true, 4: true, 5: false} {
		if vm.inProgram(off) != want {
			t.Errorf("inProgram(%d) != %v", off, want)
		}
	}
	if !vm.shownSite(1, 100) || vm.shownSite(0, 100) || !vm.shownSite(0, 3) {
		t.Fatal("shownSite")
	}
	// Every frame is outside the span: no lines, and a failure is its own line.
	if got := vm.StackTrace(); got != "" {
		t.Fatalf("hidden frames: %q", got)
	}
	if got := vm.StackTraceAt(&throw, 0); got != "\n    at main.js:2:3" {
		t.Fatalf("hidden frames, located failure: %q", got)
	}
}

func TestCallLocationFrames(t *testing.T) {
	vm := newTestVM()
	if _, ok := vm.CallLocation(); ok {
		t.Fatal("no frames: no location")
	}
	vm.Frames = []Frame{{Kind: FrameNative, Name: "push"}, {Kind: FrameHost, Name: "fetch"}, {Kind: FrameCode}}
	if _, ok := vm.CallLocation(); ok {
		t.Fatal("no program frames: no location")
	}

	vm2, throw := syncStackVM(t)
	vm2.Frames = append(vm2.Frames, Frame{Kind: FrameNative, Name: "inner"})
	site, ok := vm2.CallLocation()
	if !ok || site.Offset() != throw || site.Source() != 0 {
		t.Fatalf("innermost program frame: %+v %v", site, ok)
	}
	// The innermost program frame decides, even when it has no site yet.
	vm2.Frames = append(vm2.Frames, Frame{Kind: FrameCode, Proto: vm2.Frames[1].Proto, PC: 0})
	if _, ok := vm2.CallLocation(); ok {
		t.Fatal("frame before its first instruction has no site")
	}
}

func TestParkedFrameAndAwaiter(t *testing.T) {
	vm := newTestVM()
	if _, _, _, ok := vm.parkedFrame(0); ok {
		t.Fatal("no coroutines")
	}
	p := &FuncProto{Meta: &ProtoMeta{Pos: []uint32{1, 2, 3}}}
	callee := vm.NewNative("c", 0, nil)
	slot := ObjValue(vm.NewObject())
	vm.Coroutines = []Coroutine{
		{},
		{Saved: &SavedCoroutine{}},
		{Saved: &SavedCoroutine{Frames: []Frame{{Kind: FrameAsync}}}},
		{Saved: &SavedCoroutine{Frames: []Frame{{Kind: FrameAsync, Proto: p, PC: 3, Callee: NoID}}, Stack: []Value{slot}}},
		{Saved: &SavedCoroutine{Frames: []Frame{{Kind: FrameAsync, Proto: p, PC: 2, Callee: NoID}}}},
		{Saved: &SavedCoroutine{Frames: []Frame{{Kind: FrameCode}, {Kind: FrameAsync, Proto: p, PC: 1, Callee: callee}}}},
	}
	for c := uint32(0); c < 3; c++ {
		if _, _, _, ok := vm.parkedFrame(c); ok {
			t.Fatalf("coroutine %d has no parked frame", c)
		}
	}
	if proto, pc, cal, ok := vm.parkedFrame(3); !ok || proto != p || pc != 3 || !SameValue(cal, slot) {
		t.Fatalf("callee from the stack: %v %d %v", ok, pc, cal)
	}
	if _, _, cal, ok := vm.parkedFrame(4); !ok || cal.Kind != ValUndef {
		t.Fatalf("no callee: %v", cal)
	}
	if _, pc, cal, ok := vm.parkedFrame(5); !ok || pc != 1 || !SameValue(cal, ObjValue(callee)) {
		t.Fatalf("innermost frame's callee: %v", cal)
	}
	if _, _, _, ok := vm.parkedFrame(6); ok {
		t.Fatal("out of range")
	}

	if _, ok := vm.awaiter(vm.NewObject()); ok {
		t.Fatal("not a promise")
	}
	if _, ok := vm.awaiter(NoID); ok {
		t.Fatal("no object")
	}
	pr := vm.NewPromise()
	vm.GetObj(pr).Promise.Reactions = []Reaction{{Kind: ReactionThen, Derived: NoID}}
	if _, ok := vm.awaiter(pr); ok {
		t.Fatal("no await reaction")
	}
	vm.GetObj(pr).Promise.Reactions = append(vm.GetObj(pr).Promise.Reactions, Reaction{Kind: ReactionAwait, Coroutine: 4}, Reaction{Kind: ReactionAwait, Coroutine: 5})
	if c, ok := vm.awaiter(pr); !ok || c != 4 {
		t.Fatalf("first await reaction: %d %v", c, ok)
	}
}

func TestStackTraceAsyncChainStops(t *testing.T) {
	vm := newTestVM()
	vm.Code = "async function inner() {\n  throw x;\n}\n"
	throwAt := uint32(strings.Index(vm.Code, "throw"))
	inner := &FuncProto{Name: vm.Atoms.Intern("inner"), IsAsync: true, Meta: &ProtoMeta{Pos: []uint32{throwAt}}}
	want := "\n    at inner (main.js:2:3)"
	frames := []Frame{{Kind: FrameAsync, Proto: inner, Callee: NoID, PC: 1, Coroutine: 0}}

	// The awaiting coroutine has no saved frame.
	p := vm.NewPromise()
	vm.GetObj(p).Promise.Reactions = []Reaction{{Kind: ReactionAwait, Coroutine: 1}}
	vm.Coroutines = []Coroutine{{Promise: p, Running: true}, {}}
	vm.Frames = frames
	if got := vm.StackTrace(); got != want {
		t.Fatalf("no parked frame: %q", got)
	}
	// The root has no promise, or is out of range.
	vm.Coroutines[0].Promise = NoID
	if got := vm.StackTrace(); got != want {
		t.Fatalf("no promise: %q", got)
	}
	vm.Frames[0].Coroutine = 7
	if got := vm.StackTrace(); got != want {
		t.Fatalf("out of range: %q", got)
	}
	// Nobody awaits the root.
	vm.Frames[0].Coroutine = 0
	vm.Coroutines[0].Promise = vm.NewPromise()
	if got := vm.StackTrace(); got != want {
		t.Fatalf("no awaiter: %q", got)
	}
}

func TestErrorObjAndDisplayText(t *testing.T) {
	vm := newTestVM()
	plain := vm.NewObject()
	if vm.errorObj(plain) != nil || vm.errorObj(NoID) != nil || vm.errorObj(ID(1<<30)) != nil {
		t.Fatal("errorObj of a non-error")
	}
	errID := vm.NewError("Error", "x")
	if vm.errorObj(errID) == nil {
		t.Fatal("errorObj of an error")
	}

	// A host failure on a non-error object with a stack still gets its lines.
	vm.AddStack(plain, "")
	vm.LocateHostFailure(plain, 0, 0, NoID)
	if p, _ := vm.GetObj(plain).Own(vm.Names.Stack); vm.Text(p.Value) != "\n    at main.js:1:1" {
		t.Fatalf("non-error stack: %q", vm.Text(p.Value))
	}
	// Without a stack property nothing is added.
	bare := vm.NewObject()
	vm.LocateHostFailure(bare, 0, 0, NoID)
	if _, ok := vm.GetObj(bare).Own(vm.Names.Stack); ok {
		t.Fatal("no stack property added")
	}

	cases := []struct {
		v    Value
		want string
	}{
		{vm.NewString("txt"), "txt"},
		{NumValue(1.5), "1.5"},
		{NumValue(math.Inf(-1)), "-Infinity"},
		{BoolValue(true), "true"},
		{BoolValue(false), "false"},
		{NullValue(), "null"},
		{UndefValue(), "undefined"},
		{SymValue(SymIterator), "Symbol(Symbol.iterator)"},
		{ObjValue(vm.NewObject()), "{}"},
	}
	for _, c := range cases {
		if got := vm.displayText(c.v); got != c.want {
			t.Errorf("displayText(%v) = %q want %q", c.v, got, c.want)
		}
	}

	odd := vm.Alloc(NewObj(KindError, NoID))
	vm.DefineProp(odd, vm.Names.Name, NumValue(42), PropHidden)
	vm.DefineProp(odd, vm.Names.Message, BoolValue(false), PropHidden)
	if got := vm.ErrorToString(odd); got != "42: false" {
		t.Fatalf("non-string name and message: %q", got)
	}
	vm.DefineProp(odd, vm.Names.Name, vm.NewString(""), PropHidden)
	if got := vm.ErrorToString(odd); got != "false" {
		t.Fatalf("empty name: %q", got)
	}
	if errorHeader("", "") != "" || errorHeader("N", "") != "N" || errorHeader("", "m") != "m" || errorHeader("N", "m") != "N: m" {
		t.Fatal("errorHeader")
	}
}
