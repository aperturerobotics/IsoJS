package host

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// The test262 harness globals, for the parity runner only: $assert with its
// checks, compareArray, Test262Error, $DONE and $DONOTEVALUATE are host
// functions; assert itself is program code the runner prepends.

// Test262Run is how a test262 program ended.
type Test262Run struct {
	// Err is the failure the run ended with, or nil.
	Err *Diagnostic
	// DoneCalled records whether $DONE was called.
	DoneCalled bool
	// DoneError is what $DONE was called with, shown, or nil when it was
	// called without an error.
	DoneError *string
}

// test262Grace is how long past its timeout a run gets before the runner
// gives up on it.
var test262Grace = 2 * time.Second

// RunTest262 runs an assembled test262 source with the harness globals on its
// own goroutine: exec compiles and runs code in the VM it is given. A panic is
// an internal error, and a run that outlives its timeout by far is a timeout.
func RunTest262(code string, timeoutMS uint64, exec func(vm *VM, code string) error) Test262Run {
	// Run the test on its own goroutine and collect its diagnostic through a channel.
	state := &Test262State{}
	out := make(chan *Diagnostic, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				out <- &Diagnostic{Kind: DiagUncaught, Message: "Internal interpreter error."}
			}
		}()
		out <- runTest262Here(code, timeoutMS, exec, state)
	}()
	var err *Diagnostic
	if timeoutMS == 0 {
		err = <-out
	} else {
		timer := time.NewTimer(time.Duration(timeoutMS)*time.Millisecond + test262Grace)
		defer timer.Stop()
		select {
		case err = <-out:
		case <-timer.C:
			err = &Diagnostic{Kind: DiagTimeout, Message: fmt.Sprintf("The run exceeded its time limit of %d ms.", timeoutMS)}
		}
	}
	called, doneErr := state.Result()
	return Test262Run{Err: err, DoneCalled: called, DoneError: doneErr}
}

// runTest262Here runs code in a fresh VM on this goroutine.
func runTest262Here(code string, timeoutMS uint64, exec func(vm *VM, code string) error, state *Test262State) *Diagnostic {
	// Create a VM with the timeout and install the harness.
	limits := DefaultLimits()
	limits.TimeoutMS = timeoutMS
	vm := NewVM(BareRunHost(), limits, nil)
	InstallTest262Harness(vm, state)
	err := exec(vm, code)
	if vm.Fatal != nil {
		return vm.Fatal
	}
	if err == nil {
		return nil
	}
	return test262Failure(vm, err)
}

// test262Failure is the diagnostic for what a run threw or failed with.
func test262Failure(vm *VM, err error) *Diagnostic {
	switch e := err.(type) {
	case *Diagnostic:
		return e
	case *Thrown:
		if id, ok := e.Value.AsObj(); ok {
			if o := vm.GetObj(id); o != nil && o.Kind == KindError {
				kind := DiagUncaught
				if o.Failure != nil {
					kind = o.Failure.Kind
				}
				return &Diagnostic{Kind: kind, Message: vm.ErrorToString(id)}
			}
		}
		return &Diagnostic{Kind: DiagUncaught, Message: "Uncaught: " + ShowTest262Value(vm, e.Value)}
	}
	return &Diagnostic{Kind: DiagInternal, Message: err.Error()}
}

// InstallTest262Harness defines the harness globals in vm, recording $DONE
// calls in state.
func InstallTest262Harness(vm *VM, state *Test262State) {
	// Create the Test262Error prototype and a helper that makes functions sharing it.
	proto := vm.Alloc(NewObj(KindOrdinary, vm.Realm.ObjectProto))
	vm.DefineProp(proto, vm.Names.Name, vm.NewString("Test262Error"), PropHidden)
	vm.DefineProp(proto, vm.Names.Message, vm.NewString(""), PropHidden)
	withProto := func(name string, length uint32, fn NativeFunc) ID {
		id := vm.NewNative(name, length, fn)
		vm.GetObj(id).Native.Data = []Value{ObjValue(proto)}
		return id
	}
	global := func(name string, id ID) { vm.Globals[vm.Atoms.Intern(name)] = ObjValue(id) }

	// Define the Test262Error constructor and link it to its prototype.
	ctor := withProto("Test262Error", 1, test262Error)
	vm.GetObj(ctor).Native.Ctor = true
	vm.DefineProp(ctor, vm.Names.Prototype, ObjValue(proto), 0)
	vm.DefineProp(proto, vm.Names.Constructor, ObjValue(ctor), PropHidden)
	vm.DefineProp(ctor, vm.Atoms.Intern("thrower"), ObjValue(withProto("thrower", 1, test262Thrower)), PropHidden)
	global("Test262Error", ctor)

	// Define compareArray and its format helper as globals.
	compare := withProto("compareArray", 2, compareArray)
	vm.DefineProp(compare, vm.Atoms.Intern("format"), ObjValue(vm.NewNative("format", 1, compareFormat)), PropHidden)
	global("compareArray", compare)

	// Define the assert function with its method table.
	assert := withProto("$assert", 2, assertTrue)
	for _, c := range []struct {
		name   string
		length uint32
		fn     NativeFunc
	}{
		{"sameValue", 3, assertSameValue},
		{"notSameValue", 3, assertNotSameValue},
		{"compareArray", 3, assertCompareArray},
		{"notThrown", 2, assertNotThrown},
		{"thrown", 3, assertThrown},
		{"throws", 3, assertThrows},
	} {
		vm.DefineProp(assert, vm.Atoms.Intern(c.name), ObjValue(withProto(c.name, c.length, c.fn)), PropHidden)
	}
	global("$assert", assert)

	// Define $DONE, which records how the asynchronous test finished.
	global("$DONE", vm.NewNative("$DONE", 1, func(vm *VM, _ Value, args []Value) (Value, error) {
		var shown *string
		if e := argAt(args, 0); e.Kind != ValUndef {
			s := ShowTest262Value(vm, e)
			shown = &s
		}
		state.Done(shown)
		return UndefValue(), nil
	}))
	global("$DONOTEVALUATE", vm.NewNative("$DONOTEVALUATE", 0, func(vm *VM, _ Value, _ []Value) (Value, error) {
		return UndefValue(), &Thrown{Value: vm.NewString("Test262: This statement should not be evaluated.")}
	}))
}

// harnessProto is the Test262Error prototype every harness function carries.
func harnessProto(vm *VM) ID {
	if o := vm.GetObj(vm.CurrentCallee); o != nil && o.Native != nil && len(o.Native.Data) > 0 {
		if id, ok := o.Native.Data[0].AsObj(); ok {
			return id
		}
	}
	return vm.Realm.ObjectProto
}

// harnessError makes a Test262Error with message.
func harnessError(vm *VM, message string) Value {
	return makeFailure(vm, harnessProto(vm), message, DiagUncaught)
}

// harnessFail throws a Test262Error with message.
func harnessFail(vm *VM, message string) (Value, error) {
	return UndefValue(), throwValue(harnessError(vm, message))
}

func test262Error(vm *VM, _ Value, args []Value) (Value, error) {
	message := ""
	if m := argAt(args, 0); m.Kind != ValUndef {
		message = stringOf(vm, m)
	}
	return harnessError(vm, message), nil
}

func test262Thrower(vm *VM, _ Value, args []Value) (Value, error) {
	return harnessFail(vm, stringOf(vm, argAt(args, 0)))
}

// stringOf is the string conversion of v, without running program code.
func stringOf(vm *VM, v Value) string {
	switch v.Kind {
	case ValUndef:
		return "undefined"
	case ValNull:
		return "null"
	case ValBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case ValNum:
		return FormatNumber(v.Num)
	case ValStr:
		return vm.Text(v)
	case ValBig:
		if int(v.Ref) < len(vm.BigInts) {
			return vm.BigInts[v.Ref].String()
		}
	case ValObj:
		id, _ := v.AsObj()
		if o := vm.GetObj(id); o != nil && o.Kind == KindError {
			return vm.ErrorToString(id)
		}
	}
	return vm.FormatValue(v)
}

// test262SameValue is SameValue, comparing strings by their text.
func test262SameValue(vm *VM, a, b Value) bool {
	if a.Kind == ValNum && b.Kind == ValNum {
		x, y := a.Num, b.Num
		return (math.IsNaN(x) && math.IsNaN(y)) || (x == y && math.Signbit(x) == math.Signbit(y))
	}
	return strictEqual(vm, a, b)
}

// strictEqual is ===.
func strictEqual(vm *VM, a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValUndef, ValNull:
		return true
	case ValBool:
		return a.Bool == b.Bool
	case ValNum:
		return a.Num == b.Num
	case ValStr:
		return a.Ref == b.Ref || vm.Text(a) == vm.Text(b)
	case ValBig:
		if a.Ref == b.Ref {
			return true
		}
		if int(a.Ref) < len(vm.BigInts) && int(b.Ref) < len(vm.BigInts) {
			return vm.BigInts[a.Ref].Int.Cmp(vm.BigInts[b.Ref].Int) == 0
		}
		return false
	}
	return a.Ref == b.Ref
}

// arraysEqual compares two arrays element by element with SameValue: holes
// in the actual array are not compared, and a hole in the expected one reads
// as undefined.
func arraysEqual(vm *VM, a, b Value) bool {
	// Both values must be objects.
	ai, ok1 := a.AsObj()
	bi, ok2 := b.AsObj()
	if !ok1 || !ok2 {
		return false
	}
	x, y := vm.GetObj(ai), vm.GetObj(bi)
	if x == nil || y == nil || x.Kind != KindArray || y.Kind != KindArray || len(x.Elems) != len(y.Elems) {
		return false
	}
	for i, xv := range x.Elems {
		if xv.Kind == ValUninit {
			continue
		}
		yv := y.Elems[i]
		if yv.Kind == ValUninit {
			yv = UndefValue()
		}
		if !test262SameValue(vm, xv, yv) {
			return false
		}
	}
	return true
}

// prefix is a message argument followed by a space, or nothing.
func prefix(vm *VM, message Value) string {
	if message.Kind == ValUndef {
		return ""
	}
	return stringOf(vm, message) + " "
}

func compareArray(vm *VM, _ Value, args []Value) (Value, error) {
	return BoolValue(arraysEqual(vm, argAt(args, 0), argAt(args, 1))), nil
}

func compareFormat(vm *VM, _ Value, args []Value) (Value, error) {
	return vm.NewString(ShowTest262Value(vm, argAt(args, 0))), nil
}

func assertTrue(vm *VM, _ Value, args []Value) (Value, error) {
	// A true boolean passes.
	v := argAt(args, 0)
	if v.Kind == ValBool && v.Bool {
		return UndefValue(), nil
	}
	m := argAt(args, 1)
	if m.Kind == ValUndef {
		return harnessFail(vm, "Expected true but got "+ShowTest262Value(vm, v))
	}
	return harnessFail(vm, stringOf(vm, m))
}

func assertSameValue(vm *VM, _ Value, args []Value) (Value, error) {
	a, b := argAt(args, 0), argAt(args, 1)
	if test262SameValue(vm, a, b) {
		return UndefValue(), nil
	}
	return harnessFail(vm, fmt.Sprintf("%sExpected SameValue(«%s», «%s») to be true",
		prefix(vm, argAt(args, 2)), ShowTest262Value(vm, a), ShowTest262Value(vm, b)))
}

func assertNotSameValue(vm *VM, _ Value, args []Value) (Value, error) {
	a, b := argAt(args, 0), argAt(args, 1)
	if !test262SameValue(vm, a, b) {
		return UndefValue(), nil
	}
	return harnessFail(vm, fmt.Sprintf("%sExpected SameValue(«%s», «%s») to be false",
		prefix(vm, argAt(args, 2)), ShowTest262Value(vm, a), ShowTest262Value(vm, b)))
}

func assertCompareArray(vm *VM, _ Value, args []Value) (Value, error) {
	a, b := argAt(args, 0), argAt(args, 1)
	if arraysEqual(vm, a, b) {
		return UndefValue(), nil
	}
	return harnessFail(vm, fmt.Sprintf("Actual %s and expected %s should have the same contents. %s",
		ShowTest262Value(vm, a), ShowTest262Value(vm, b), prefix(vm, argAt(args, 2))))
}

// expectedName names an expected error constructor.
func expectedName(vm *VM, ctor Value) string {
	if id, ok := ctor.AsObj(); ok && vm.IsCallable(ctor) {
		if name, err := vm.Get(id, vm.Names.Name); err == nil {
			if name.Kind == ValStr {
				return vm.Text(name)
			}
			return ShowTest262Value(vm, name)
		}
	}
	return ShowTest262Value(vm, ctor)
}

func assertNotThrown(vm *VM, _ Value, args []Value) (Value, error) {
	return harnessFail(vm, fmt.Sprintf("%sExpected a %s to be thrown but no exception was thrown at all",
		prefix(vm, argAt(args, 1)), expectedName(vm, argAt(args, 0))))
}

func assertThrown(vm *VM, _ Value, args []Value) (Value, error) {
	return checkThrown(vm, argAt(args, 0), argAt(args, 2), prefix(vm, argAt(args, 1)))
}

// checkThrown checks that thrown is an object made by expected.
func checkThrown(vm *VM, expected, thrown Value, p string) (Value, error) {
	// The thrown value must be an object.
	id, ok := thrown.AsObj()
	if !ok {
		return harnessFail(vm, p+"Thrown value was not an object!")
	}
	actual, err := vm.Get(id, vm.Names.Constructor)
	if err != nil {
		return UndefValue(), err
	}
	if strictEqual(vm, actual, expected) {
		return UndefValue(), nil
	}
	return harnessFail(vm, fmt.Sprintf("%sExpected a %s but got a %s (%s)",
		p, expectedName(vm, expected), ShowTest262Value(vm, actual), stringOf(vm, thrown)))
}

// assertThrows is assert.throws(expected, fn, message): it calls fn and
// checks it throws an object made by expected.
func assertThrows(vm *VM, _ Value, args []Value) (Value, error) {
	// Read the arguments and require a callable.
	expected, fn := argAt(args, 0), argAt(args, 1)
	p := prefix(vm, argAt(args, 2))
	if !vm.IsCallable(fn) {
		return harnessFail(vm, p+"assert.throws requires two arguments: the error constructor and a function to run")
	}
	_, err := vm.Call(fn, UndefValue(), nil)
	if err == nil {
		return harnessFail(vm, fmt.Sprintf("%sExpected a %s to be thrown but no exception was thrown at all", p, expectedName(vm, expected)))
	}
	t, ok := err.(*Thrown)
	if !ok {
		return UndefValue(), err
	}
	return checkThrown(vm, expected, t.Value, p)
}

// ShowTest262Value shows a value as the harness's failure messages do.
func ShowTest262Value(vm *VM, v Value) string {
	return show262(vm, v, 0)
}

// maxShowDepth bounds how deep ShowTest262Value descends into arrays.
const maxShowDepth = 64

func show262(vm *VM, v Value, depth int) string {
	switch v.Kind {
	case ValStr:
		return quoteJSON(vm.Text(v))
	case ValNum:
		if v.Num == 0 && math.Signbit(v.Num) {
			return "-0"
		}
	case ValObj:
		id, _ := v.AsObj()
		o := vm.GetObj(id)
		if o == nil {
			break
		}
		switch {
		case o.Kind == KindArray:
			if depth >= maxShowDepth {
				return "[...]"
			}
			items := append([]Value(nil), o.Elems...)
			parts := make([]string, len(items))
			for i, item := range items {
				if item.Kind != ValUninit {
					parts[i] = show262(vm, item, depth+1)
				}
			}
			return "[" + strings.Join(parts, ", ") + "]"
		case o.Kind == KindFunction:
			return "program function"
		case o.IsCallable():
			if p, ok := vm.Lookup(id, vm.Names.Name); ok && p.Flags&PropAccessor == 0 {
				return stringOf(vm, p.Value)
			}
			return ""
		}
		m, ok := vm.Lookup(id, vm.Names.Message)
		if !ok || m.Flags&PropAccessor != 0 || m.Value.Kind != ValStr {
			return "object"
		}
		name := "object"
		if n, ok := vm.Lookup(id, vm.Names.Name); ok && n.Flags&PropAccessor == 0 && n.Value.Kind != ValUndef {
			name = stringOf(vm, n.Value)
		}
		return name + ": " + vm.Text(m.Value)
	}
	return vm.FormatValue(v)
}

// quoteJSON quotes s as JSON.stringify does.
func quoteJSON(s string) string {
	// Quote the string, escaping each rune.
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '"':
			b.WriteString("\\\"")
		case r == '\\':
			b.WriteString("\\\\")
		case r == '\n':
			b.WriteString("\\n")
		case r == '\r':
			b.WriteString("\\r")
		case r == '\t':
			b.WriteString("\\t")
		case r == '\b':
			b.WriteString("\\b")
		case r == '\f':
			b.WriteString("\\f")
		case r < 0x20 || (r == utf8.RuneError && size == 1):
			fmt.Fprintf(&b, "\\u%04x", s[i])
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}
