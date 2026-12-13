package sessions

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValAndArgsPrimitives(t *testing.T) {
	// Verify Val constructors, normalization of uninit, and extractors.
	if !Undefined().IsUndefined() || !ValOf(ValueUninit()).IsUndefined() {
		t.Fatal("expected Undefined and ValueUninit to be undefined")
	}
	if !Null().IsNull() || Null().IsUndefined() {
		t.Fatal("expected Null to be null and not undefined")
	}
	if b, ok := Bool(true).AsBool(); !ok || !b {
		t.Fatalf("expected Bool(true), got %v %v", b, ok)
	}
	if _, ok := Null().AsBool(); ok {
		t.Fatal("expected Null().AsBool() to fail")
	}
	if n, ok := Num(3.5).AsFloat64(); !ok || n != 3.5 {
		t.Fatalf("expected Num(3.5), got %v %v", n, ok)
	}
	if _, ok := Bool(false).AsFloat64(); ok {
		t.Fatal("expected Bool().AsFloat64() to fail")
	}

	// Verify Args receiver, length, emptiness, and bounds-safe indexing.
	empty := NewArgs(ValueNull(), nil)
	if !empty.IsEmpty() || empty.Len() != 0 || !empty.This().IsNull() || !empty.Get(0).IsUndefined() {
		t.Fatal("unexpected empty Args behavior")
	}
	args := NewArgs(ValueBool(true), []Value{ValueNum(10), ValueNum(20)})
	if args.IsEmpty() || args.Len() != 2 {
		t.Fatalf("unexpected Args len=%d", args.Len())
	}
	if n, ok := args.Get(1).AsFloat64(); !ok || n != 20 {
		t.Fatalf("expected args.Get(1)==20, got %v %v", n, ok)
	}
	if !args.Get(-1).IsUndefined() || !args.Get(2).IsUndefined() {
		t.Fatal("expected out-of-bounds Args.Get to return Undefined")
	}
}

func TestSessionStartCallSaveRestoreAndEval(t *testing.T) {
	// Start a durable session exporting a regular function and a getter-backed function.
	rt := NewRuntime()
	exportMod := &CompiledModule{
		Name: "init.js",
		Hash: 0x1234,
		Entry: func(vm *VM) (Value, *Value) {
			vm.BytecodeHash = 0x1234
			objID := vm.NewObject()
			fp := vm.FunctionProto
			addID := vm.Alloc(Obj{
				Proto: &fp,
				Kind:  ObjNative,
				Native: &NativeData{
					Name: vm.Atoms.Intern("add"),
					Direct: func(_ *VM, _ Value, args []Value) (Value, *Value) {
						var sum float64
						for _, a := range args {
							sum += a.Num
						}
						return ValueNum(sum), nil
					},
				},
			})
			vm.Heap.Objs[objID].Props = append(vm.Heap.Objs[objID].Props, Prop{
				Key:   vm.Atoms.Intern("add"),
				Flags: PropEnumerable | PropWritable | PropConfigurable,
				Val:   ValueObj(addID),
			})
			getterID := vm.Alloc(Obj{
				Proto: &fp,
				Kind:  ObjNative,
				Native: &NativeData{
					Name: vm.Atoms.Intern("getMul"),
					Direct: func(v *VM, _ Value, _ []Value) (Value, *Value) {
						return ValueObj(addID), nil
					},
				},
			})
			vm.Heap.Objs[objID].Props = append(vm.Heap.Objs[objID].Props, Prop{
				Key:    vm.Atoms.Intern("viaGetter"),
				Flags:  PropEnumerable | PropConfigurable | PropAccessor,
				Getter: ValueObj(getterID),
			})
			return ValueObj(objID), nil
		},
	}

	sess, out := rt.StartSession(Code{Module: exportMod}, ProgramOptions{Metadata: map[string]string{"env": "test"}})
	if out.Err != nil || sess.IsFatal() {
		t.Fatalf("unexpected startup error: %v", out.Err)
	}

	// Call exported function, getter-backed export, and missing export.
	res := sess.Call("add", []Data{2.0, 5.0})
	if res.Err != nil || res.Value != 7.0 {
		t.Fatalf("expected 7.0, got val=%v err=%v", res.Value, res.Err)
	}
	resG := sess.Call("viaGetter", []Data{3.0, 4.0})
	if resG.Err != nil || resG.Value != 7.0 {
		t.Fatalf("expected 7.0 via getter, got val=%v err=%v", resG.Value, resG.Err)
	}
	missing := sess.Call("nope", nil)
	if missing.Err == nil || !strings.Contains(missing.Err.Message, "no function nope") {
		t.Fatalf("expected missing function error, got %+v", missing)
	}

	// EvalModule and EvalCompiled work and respect syntax errors.
	modOut := sess.EvalModule("RETURN_STR: hello", "m.js")
	if modOut.Err != nil || modOut.Value != "hello" {
		t.Fatalf("expected hello, got %+v", modOut)
	}
	synOut := sess.EvalModule("SYNTAX_ERROR: bad token", "bad.js")
	if synOut.Err == nil || synOut.Err.Kind != DiagnosticParseError {
		t.Fatalf("expected ParseError, got %+v", synOut)
	}

	// Save and restore a Snapshot, verifying BuildID, BytecodeHash, and refusal checks.
	snap, err := sess.Save()
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if snap.BuildID() == "" || snap.BytecodeHash() != 0x1234 {
		t.Fatalf("unexpected snapshot metadata: build=%q hash=%x", snap.BuildID(), snap.BytecodeHash())
	}
	restored, err := rt.RestoreSession(snap)
	if err != nil {
		t.Fatalf("RestoreSession failed: %v", err)
	}
	if restored.IsFatal() {
		t.Fatal("expected restored session not to be fatal")
	}

	// Verify Save refusal conditions and RestoreSession error cases.
	if _, err := rt.RestoreSession(nil); err == nil {
		t.Fatal("expected error restoring nil snapshot")
	}
	sess.program.sessionVM().Host.SuspendGuards = 1
	if _, err := sess.Save(); err == nil {
		t.Fatal("expected SuspendGuard refusal")
	} else if se, ok := err.(*SuspendError); !ok || se.Refusal != RefusalSuspendGuard {
		t.Fatalf("expected RefusalSuspendGuard, got %v", err)
	}
	sess.program.sessionVM().Host.SuspendGuards = 0

	// Verify AllocatedBytes and shared-module deduplication across sessions.
	seen := make(map[uintptr]struct{})
	b1 := sess.AllocatedBytesDedup(seen)
	b2 := restored.AllocatedBytesDedup(seen)
	if b1.TotalBytes <= 0 || b1.SharedBytes <= 0 {
		t.Fatalf("expected positive bytes for first session, got %+v", b1)
	}
	if b2.SharedBytes >= b1.SharedBytes {
		t.Fatalf("expected deduplicated shared bytes on second session: b1=%+v b2=%+v", b1, b2)
	}
	if sess.AllocatedBytes().TotalBytes <= 0 {
		t.Fatal("expected positive AllocatedBytes")
	}
}

func TestHostCtxObjectsArraysBytesGlobalsAndHostItems(t *testing.T) {
	// Set up a VM with lazy builtin and host globals and wrap it in HostCtx.
	vm := NewVM(Limits{})
	vm.BuiltinGlobals["Math"] = func(v *VM) Value { return ValueObj(v.NewObject()) }
	vm.HostGlobals["HostVal"] = func(v *VM) Value { return v.StringOfStr("from-host") }
	ctx := NewHostCtx(vm, nil)

	// Test Object, Set, Get, Keys, ForEachOwn, Freeze, IsFrozen, ObjectID.
	obj := ctx.Object()
	if ctx.TypeOf(obj) != "object" || ctx.IsArray(obj) {
		t.Fatal("unexpected TypeOf/IsArray on plain object")
	}
	if err := ctx.Set(obj, "a", Num(1)); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if err := ctx.Set(obj, "b", ctx.String("two")); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	gotA, err := ctx.Get(obj, "a")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if n, ok := gotA.AsFloat64(); !ok || n != 1 {
		t.Fatalf("expected 1, got %v", gotA)
	}
	gotB, _ := ctx.Get(obj, "b")
	if s, ok := ctx.Text(gotB); !ok || s != "two" {
		t.Fatalf("expected 'two', got %q %v", s, ok)
	}
	var seenStr string
	if !ctx.WithStr(gotB, func(s string) { seenStr = s }) || seenStr != "two" {
		t.Fatalf("WithStr failed: %q", seenStr)
	}
	keys := ctx.Keys(obj)
	if len(keys) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(keys))
	}
	var walked []string
	err = ctx.ForEachOwn(obj, func(k string, _ Val) error {
		walked = append(walked, k)
		return nil
	})
	if err != nil || len(walked) != 2 || walked[0] != "a" || walked[1] != "b" {
		t.Fatalf("ForEachOwn unexpected: %v err=%v", walked, err)
	}

	// Verify ObjectID stability and Freeze/IsFrozen behavior.
	oid1, ok1 := ctx.ObjectID(obj)
	oid2, ok2 := ctx.ObjectID(obj)
	if !ok1 || !ok2 || oid1 == 0 || oid1 != oid2 {
		t.Fatalf("expected stable non-zero ObjectID, got %d %d", oid1, oid2)
	}
	if _, ok := ctx.ObjectID(Num(1)); ok {
		t.Fatal("expected primitive ObjectID to return false")
	}
	if ctx.IsFrozen(obj) || !ctx.Freeze(obj) || !ctx.IsFrozen(obj) {
		t.Fatal("expected Freeze/IsFrozen to transition object to frozen")
	}
	if err := ctx.Set(obj, "c", Num(3)); err == nil {
		t.Fatal("expected Set on frozen object to fail")
	}

	// Test Array, GetIndex, SetIndex, ArrayPush (fast path, circular, frozen, non-array).
	arr := ctx.Array([]Val{Num(10)})
	if !ctx.IsArray(arr) {
		t.Fatal("expected IsArray true")
	}
	pushed, err := ctx.ArrayPush(arr, Num(20))
	if err != nil || !pushed {
		t.Fatalf("ArrayPush failed: %v %v", pushed, err)
	}
	if err := ctx.SetIndex(arr, 1, Num(25)); err != nil {
		t.Fatalf("SetIndex failed: %v", err)
	}
	v1, err := ctx.GetIndex(arr, 1)
	if err != nil {
		t.Fatalf("GetIndex failed: %v", err)
	}
	if n, _ := v1.AsFloat64(); n != 25 {
		t.Fatalf("expected 25, got %v", n)
	}
	if _, err := ctx.ArrayPush(arr, arr); err == nil {
		t.Fatal("expected circular ArrayPush to fail")
	}
	if pushed, err := ctx.ArrayPush(obj, Num(1)); err != nil || pushed {
		t.Fatalf("expected ArrayPush on non-array to return (false, nil), got (%v, %v)", pushed, err)
	}
	ctx.Freeze(arr)
	if _, err := ctx.ArrayPush(arr, Num(30)); err == nil {
		t.Fatal("expected ArrayPush on frozen array to fail")
	}

	// Test NewBytes, Bytes, BytesMut, and Freeze rejection on non-empty typed arrays.
	buf := ctx.NewBytes([]byte{1, 2, 3})
	raw, ok := ctx.Bytes(buf)
	if !ok || len(raw) != 3 || raw[1] != 2 {
		t.Fatalf("unexpected Bytes: %v %v", raw, ok)
	}
	mut, ok := ctx.BytesMut(buf)
	if !ok {
		t.Fatal("expected BytesMut ok")
	}
	mut[1] = 99
	if b, _ := ctx.Bytes(buf); b[1] != 99 {
		t.Fatal("expected in-place BytesMut mutation")
	}
	if ctx.Freeze(buf) {
		t.Fatal("expected Freeze to return false for non-empty typed array")
	}
	emptyBuf := ctx.NewBytes(nil)
	if !ctx.Freeze(emptyBuf) {
		t.Fatal("expected Freeze to succeed for empty typed array")
	}

	// Test GetGlobal and SetGlobal with lazy builtin/host globals and compiled global slots.
	hv, err := ctx.GetGlobal("HostVal")
	if err != nil {
		t.Fatalf("GetGlobal failed: %v", err)
	}
	if s, _ := ctx.Text(hv); s != "from-host" {
		t.Fatalf("expected from-host, got %q", s)
	}
	if err := ctx.SetGlobal("Custom", Num(77)); err != nil {
		t.Fatalf("SetGlobal failed: %v", err)
	}
	cv, _ := ctx.GetGlobal("Custom")
	if n, _ := cv.AsFloat64(); n != 77 {
		t.Fatalf("expected 77, got %v", n)
	}

	// Test HostItems with custom get/set hooks and validation errors.
	store := map[string]Val{}
	fp := vm.FunctionProto
	getFnID := vm.Alloc(Obj{
		Proto: &fp,
		Kind:  ObjNative,
		Native: &NativeData{
			Name: vm.Atoms.Intern("get"),
			Direct: func(v *VM, _ Value, args []Value) (Value, *Value) {
				k := v.Text(StrID(args[0].ID))
				if val, ok := store[k]; ok {
					return val.v, nil
				}
				return ValueUndef(), nil
			},
		},
	})
	setFnID := vm.Alloc(Obj{
		Proto: &fp,
		Kind:  ObjNative,
		Native: &NativeData{
			Name: vm.Atoms.Intern("set"),
			Direct: func(v *VM, _ Value, args []Value) (Value, *Value) {
				k := v.Text(StrID(args[0].ID))
				store[k] = ValOf(args[1])
				return ValueUndef(), nil
			},
		},
	})
	hi, err := ctx.HostItems(Null(), ValOf(ValueObj(getFnID)), ValOf(ValueObj(setFnID)))
	if err != nil {
		t.Fatalf("HostItems failed: %v", err)
	}
	if err := ctx.Set(hi, "k1", Num(123)); err != nil {
		t.Fatalf("HostItems Set failed: %v", err)
	}
	hiVal, err := ctx.Get(hi, "k1")
	if err != nil {
		t.Fatalf("HostItems Get failed: %v", err)
	}
	if n, _ := hiVal.AsFloat64(); n != 123 {
		t.Fatalf("expected 123, got %v", n)
	}
	if _, err := ctx.HostItems(Num(1), ValOf(ValueObj(getFnID)), Undefined()); err == nil {
		t.Fatal("expected invalid proto error")
	}
	if _, err := ctx.HostItems(Null(), Num(1), Undefined()); err == nil {
		t.Fatal("expected invalid get error")
	}
	if _, err := ctx.HostItems(Null(), ValOf(ValueObj(getFnID)), Num(1)); err == nil {
		t.Fatal("expected invalid set error")
	}
	if _, err := ctx.HostItemsWithDelete(Null(), ValOf(ValueObj(getFnID)), Null(), Num(1)); err == nil {
		t.Fatal("expected invalid delete error")
	}
}

func TestFormatValReadonlyAllKinds(t *testing.T) {
	// Exercise FormatValReadonly across primitives, errors, circular objects, and special kinds.
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)

	cases := []struct {
		name string
		val  Val
		want string
	}{
		{"undef", Undefined(), "undefined"},
		{"null", Null(), "null"},
		{"true", Bool(true), "true"},
		{"false", Bool(false), "false"},
		{"num", Num(42), "42"},
		{"nan", Num(math.NaN()), "NaN"},
		{"str", ctx.String("hello"), "hello"},
		{"err", ctx.TypeError("bad"), "TypeError: bad"},
		{"bytes", ctx.NewBytes([]byte{1, 2}), "Uint8Array(2)"},
	}
	for _, tc := range cases {
		if got := ctx.FormatVal(tc.val); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	// Verify circular object formatting does not recurse infinitely.
	circ := ctx.Object()
	_ = ctx.Set(circ, "self", circ)
	if got := ctx.FormatVal(circ); got != "{ self: [Circular] }" {
		t.Fatalf("unexpected circular format: %q", got)
	}

	// Verify Date, RegExp, Map, Set, WeakMap, WeakSet, Promise, Bound, and Function formatting.
	dateID := vm.Alloc(Obj{Kind: ObjDate, DateMs: math.NaN()})
	if got := FormatValReadonly(vm, ValueObj(dateID)); got != "Invalid Date" {
		t.Fatalf("unexpected Invalid Date: %q", got)
	}
	reID := vm.Alloc(Obj{Kind: ObjRegExp, RegExp: &RegExpData{Source: "abc", Flags: "gi"}})
	if got := FormatValReadonly(vm, ValueObj(reID)); got != "/abc/gi" {
		t.Fatalf("unexpected RegExp: %q", got)
	}
	mapID := vm.Alloc(Obj{Kind: ObjMap, MapLive: 3})
	if got := FormatValReadonly(vm, ValueObj(mapID)); got != "Map(3)" {
		t.Fatalf("unexpected Map: %q", got)
	}
	setID := vm.Alloc(Obj{Kind: ObjSet, MapLive: 2})
	if got := FormatValReadonly(vm, ValueObj(setID)); got != "Set(2)" {
		t.Fatalf("unexpected Set: %q", got)
	}
	wmID := vm.Alloc(Obj{Kind: ObjWeakMap})
	if got := FormatValReadonly(vm, ValueObj(wmID)); got != "WeakMap { <items unknown> }" {
		t.Fatalf("unexpected WeakMap: %q", got)
	}
	promID := vm.Alloc(Obj{Kind: ObjPromise})
	if got := FormatValReadonly(vm, ValueObj(promID)); got != "[Promise]" {
		t.Fatalf("unexpected Promise: %q", got)
	}
}

func TestCallDirectAndErrorPropagation(t *testing.T) {
	// Verify CallDirect sync tracking, return value, and error propagation.
	vm := NewVM(Limits{})
	val, errVal := CallDirect(vm, func(ctx *HostCtx, args Args) (Val, error) {
		n, _ := args.Get(0).AsFloat64()
		return Num(n * 2), nil
	}, ValueUndef(), []Value{ValueNum(21)}, "double")
	if errVal != nil || val.Num != 42 || vm.Host.SyncDepth != 0 {
		t.Fatalf("unexpected CallDirect result: val=%+v err=%v depth=%d", val, errVal, vm.Host.SyncDepth)
	}

	_, errVal2 := CallDirect(vm, func(_ *HostCtx, _ Args) (Val, error) {
		return Val{}, errors.New("host boom")
	}, ValueUndef(), nil, "")
	if errVal2 == nil || !strings.Contains(FormatValReadonly(vm, *errVal2), "host boom") {
		t.Fatalf("expected error propagation, got %v", errVal2)
	}
}

func TestHostCtxEvalForEachSlowPathAndFormattingEdgeCases(t *testing.T) {
	// Exercise HostCtx.EvalModule, EvalCompiled, IsFatal, and ForEachOwn slow path.
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	if ctx.IsFatal() {
		t.Fatal("expected non-fatal VM initially")
	}
	res, err := ctx.EvalModule("RETURN_STR: ok", "eval.js")
	if err != nil {
		t.Fatalf("HostCtx.EvalModule failed: %v", err)
	}
	if s, ok := ctx.Text(res); !ok || s != "ok" {
		t.Fatalf("expected 'ok', got %q %v", s, ok)
	}
	if _, err := ctx.EvalModule("SYNTAX_ERROR: oops", "bad.js"); err == nil {
		t.Fatal("expected SyntaxError from HostCtx.EvalModule")
	} else if err.Error() == "" {
		t.Fatal("expected non-empty error string")
	}

	// Slow path of ForEachOwn on an array and formatting of arrays, functions, and escaped strings.
	arr := ctx.Array([]Val{ctx.String("a\"\\\n\r\tb"), Num(2)})
	var arrKeys []string
	if err := ctx.ForEachOwn(arr, func(k string, _ Val) error {
		arrKeys = append(arrKeys, k)
		return nil
	}); err != nil || len(arrKeys) != 2 {
		t.Fatalf("expected 2 array keys, got %v err=%v", arrKeys, err)
	}
	formattedArr := ctx.FormatVal(arr)
	if !strings.Contains(formattedArr, "\\\"\\\\") || !strings.Contains(formattedArr, "\\n\\r\\t") {
		t.Fatalf("unexpected escaped array format: %q", formattedArr)
	}

	// Format named closure, anonymous native, bound function, and bounded UTF-8 truncation.
	fnID := vm.Alloc(Obj{Kind: ObjNative, Native: &NativeData{Name: vm.Atoms.Intern("myFn")}})
	if got := FormatValReadonly(vm, ValueObj(fnID)); got != "[Function: myFn]" {
		t.Fatalf("unexpected named fn format: %q", got)
	}
	anonID := vm.Alloc(Obj{Kind: ObjNative, Native: &NativeData{}})
	if got := FormatValReadonly(vm, ValueObj(anonID)); got != "[Function (anonymous)]" {
		t.Fatalf("unexpected anonymous fn format: %q", got)
	}
	boundID := vm.Alloc(Obj{Kind: ObjBound})
	if got := FormatValReadonly(vm, ValueObj(boundID)); got != "[Function (bound)]" {
		t.Fatalf("unexpected bound fn format: %q", got)
	}
	longStr := ctx.String(strings.Repeat("é", 3000))
	if got := ctx.FormatVal(longStr); !strings.HasSuffix(got, "...") {
		t.Fatalf("expected truncated long string ending in ..., len=%d", len(got))
	}
}

// tstNative allocates a native function object backed by f.
func tstNative(vm *VM, name string, f func(vm *VM, this Value, args []Value) (Value, *Value)) Val {
	fp := vm.FunctionProto
	id := vm.Alloc(Obj{Proto: &fp, Kind: ObjNative, Native: &NativeData{Name: vm.Atoms.Intern(name), Direct: f}})
	return ValOf(ValueObj(id))
}

// tstThrower returns a native function that throws an Error with msg.
func tstThrower(vm *VM, msg string) Val {
	return tstNative(vm, "thrower", func(v *VM, _ Value, _ []Value) (Value, *Value) {
		e := v.MakeError(v.ErrorProto, msg)
		return ValueUndef(), &e
	})
}

func tstThrownText(t *testing.T, ctx *HostCtx, err error) string {
	t.Helper()
	tv, ok := ThrownVal(err)
	if !ok {
		t.Fatalf("expected *ThrownError, got %v", err)
	}
	return ctx.FormatVal(tv)
}

func TestThrownErrorHelpers(t *testing.T) {
	te := &ThrownError{Val: Num(3)}
	if te.Error() != "javascript exception" {
		t.Fatal("unexpected ThrownError message")
	}
	wrapped := fmt.Errorf("wrap: %w", te)
	if v, ok := ThrownVal(wrapped); !ok || v.v.Num != 3 {
		t.Fatal("expected ThrownVal to unwrap")
	}
	if _, ok := ThrownVal(errors.New("plain")); ok {
		t.Fatal("expected plain error not to be a ThrownError")
	}
}

func TestRestoreSessionValidation(t *testing.T) {
	rt := NewRuntime()
	if s, err := rt.RestoreSession(nil); s != nil || err == nil || err.Error() != "snapshot is nil" {
		t.Fatalf("expected nil snapshot error, got %v", err)
	}
	var se *SnapshotError
	s, err := rt.RestoreSession(&Snapshot{buildID: "other-build"})
	if s != nil || !errors.As(err, &se) || !strings.Contains(se.Message, "build_id mismatch") || !strings.Contains(se.Message, "other-build") {
		t.Fatalf("expected build_id mismatch, got %v", err)
	}

	// Empty buildID is accepted; exports, globals, hash, and modules are restored.
	mod := &CompiledModule{Name: "m"}
	restored, err := rt.RestoreSession(&Snapshot{
		bytecodeHash: 9,
		exports:      ValueNum(5),
		globals:      map[string]Value{"g": ValueNum(6)},
		modules:      []*CompiledModule{mod},
	})
	if err != nil {
		t.Fatalf("unexpected restore error: %v", err)
	}
	vm := restored.program.sessionVM()
	if vm.BytecodeHash != 9 || vm.Session.Exports.Num != 5 || len(vm.LoadedModules) != 1 || vm.LoadedModules[0] != mod {
		t.Fatal("expected restored hash, exports, and modules")
	}
	if g := vm.GlobalMap[vm.Atoms.Intern("g")]; g.Num != 6 {
		t.Fatal("expected restored global")
	}
	if _, err := rt.RestoreSession(&Snapshot{buildID: vm.BuildID}); err != nil {
		t.Fatalf("expected matching buildID to restore: %v", err)
	}
}

func TestSessionFatalPathsAndSave(t *testing.T) {
	rt := NewRuntime()
	sess, out := rt.StartSession(Code{Source: "THROW: init failed"}, ProgramOptions{Metadata: map[string]string{"m": "1"}})
	if out.Err == nil || out.Err.Message != "Error: init failed" || !sess.IsFatal() || out.Metadata["m"] != "1" {
		t.Fatalf("expected fatal startup outcome, got %+v", out)
	}
	if res := sess.Call("x", nil); res.Err != out.Err {
		t.Fatal("expected Call on fatal session to return sticky fatal")
	}
	compiled := false
	rt.Compiler = func(string, string, int) (*CompiledModule, *Diagnostic) { compiled = true; return nil, nil }
	if res := sess.EvalModule("RETURN_NUM: 1", "x.js"); res.Err != out.Err || compiled {
		t.Fatal("expected EvalModule on fatal session to skip compilation and return fatal")
	}
	var susp *SuspendError
	if _, err := sess.Save(); !errors.As(err, &susp) || susp.Refusal != RefusalSessionFailed || susp.Message != "Error: init failed" {
		t.Fatalf("expected RefusalSessionFailed on fatal Save, got %v", err)
	}

	// A session without a VM.
	empty := &Session{}
	if !empty.IsFatal() {
		t.Fatal("expected nil-program session to be fatal")
	}
	if _, err := empty.Save(); !errors.As(err, &susp) || susp.Refusal != RefusalSessionFailed {
		t.Fatalf("expected Save without VM to be refused, got %v", err)
	}
	if empty.AllocatedBytes() != (AllocatedBytes{}) {
		t.Fatal("expected zero AllocatedBytes without VM")
	}
	if res := empty.EvalModule("RETURN_NUM: 1", "x.js"); res.Err == nil || res.Err.Kind != DiagnosticExecutionFailure {
		t.Fatalf("expected no-VM diagnostic, got %+v", res)
	}

	// Compile errors on a healthy session do not poison it; nil compiler falls back to the default.
	rt2 := NewRuntime()
	good, out := rt2.StartSession(Code{Source: "RETURN_NUM: 3"}, ProgramOptions{Metadata: map[string]string{"a": "b"}})
	if out.Err != nil || out.Value != 3.0 {
		t.Fatalf("unexpected startup: %+v", out)
	}
	res := good.EvalModule("SYNTAX_ERROR: x", "bad.js")
	if res.Err == nil || res.Err.Kind != DiagnosticParseError || res.Metadata["a"] != "b" || good.IsFatal() {
		t.Fatalf("expected non-fatal compile error with metadata, got %+v", res)
	}
	rt2.Compiler = nil
	if res := good.EvalModule("RETURN_STR: ok", "ok.js"); res.Err != nil || res.Value != "ok" {
		t.Fatalf("expected default compiler fallback, got %+v", res)
	}
	if res := good.EvalCompiled(nil); res.Err == nil || !strings.Contains(res.Err.Message, "nil module") {
		t.Fatalf("expected nil module error, got %+v", res)
	}
	if res := good.Call("missing", nil); res.Err == nil {
		t.Fatal("expected calling an export on a non-object exports value to fail")
	}

	// Live sessions are not snapshotable.
	good.program.sessionVM().Live = &LiveRoots{}
	if _, err := good.Save(); !errors.As(err, &susp) || susp.Refusal != RefusalNotSnapshotable {
		t.Fatalf("expected RefusalNotSnapshotable, got %v", err)
	}
}

func TestHostItemsValidationAndShading(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	get := tstNative(vm, "get", func(*VM, Value, []Value) (Value, *Value) { return ValueNum(1), nil })
	set := tstNative(vm, "set", func(*VM, Value, []Value) (Value, *Value) { return ValueUndef(), nil })
	del := tstNative(vm, "del", func(*VM, Value, []Value) (Value, *Value) { return ValueUndef(), nil })

	cases := []struct {
		name           string
		proto, g, s, d Val
		want           string
	}{
		{"bad proto", Num(1), get, Undefined(), Undefined(), "Error: host_items: the prototype must be an object or null"},
		{"undefined proto", Undefined(), get, Undefined(), Undefined(), "Error: host_items: the prototype must be an object or null"},
		{"bad get", Null(), ctx.Object(), Undefined(), Undefined(), "Error: host_items: get must be a function"},
		{"bad set", Null(), get, Num(1), Undefined(), "TypeError: host_items: set must be a function"},
		{"bad delete", Null(), get, Null(), ctx.Object(), "TypeError: host_items: delete must be a function"},
	}
	for _, tc := range cases {
		_, err := ctx.HostItemsWithDelete(tc.proto, tc.g, tc.s, tc.d)
		if err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
		if got := tstThrownText(t, ctx, err); got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}

	// Null proto and null/undefined hooks normalize to absent.
	hi, err := ctx.HostItemsWithDelete(Null(), get, Null(), Undefined())
	if err != nil {
		t.Fatalf("HostItemsWithDelete failed: %v", err)
	}
	o := vm.Heap.Objs[hi.v.ID]
	if o.Kind != ObjHostItems || o.Proto != nil || o.HostHooks[0] != get.v || o.HostHooks[1].Kind != KindUndef || o.HostHooks[2].Kind != KindUndef {
		t.Fatalf("unexpected HostItems object: %+v", o)
	}

	// Object proto and all hooks set; during marking every referenced value is shaded.
	proto := ctx.Object()
	get2 := tstNative(vm, "get2", func(*VM, Value, []Value) (Value, *Value) { return ValueUndef(), nil })
	set2 := tstNative(vm, "set2", func(*VM, Value, []Value) (Value, *Value) { return ValueUndef(), nil })
	del2 := tstNative(vm, "del2", func(*VM, Value, []Value) (Value, *Value) { return ValueUndef(), nil })
	vm.GCStart()
	for _, v := range []Val{proto, get2, set2, del2} {
		if vm.Heap.Objs[v.v.ID].Marked {
			t.Fatal("precondition: hook values must be unmarked")
		}
	}
	hi2, err := ctx.HostItemsWithDelete(proto, get2, set2, del2)
	if err != nil {
		t.Fatalf("HostItemsWithDelete failed: %v", err)
	}
	for i, v := range []Val{proto, get2, set2, del2} {
		if !vm.Heap.Objs[v.v.ID].Marked {
			t.Fatalf("expected value %d to be shaded during marking", i)
		}
	}
	o2 := vm.Heap.Objs[hi2.v.ID]
	if o2.Proto == nil || *o2.Proto != ObjID(proto.v.ID) || o2.HostHooks[1] != set2.v || o2.HostHooks[2] != del2.v {
		t.Fatal("expected proto and hooks to be stored")
	}
	if !vm.Heap.Objs[hi2.v.ID].Marked {
		t.Fatal("expected allocation during marking to be marked")
	}

	// HostItems is HostItemsWithDelete with an absent delete hook.
	hi3, err := ctx.HostItems(Null(), get, set)
	if hi4, err := ctx.HostItemsWithDelete(Null(), get, set, del); err != nil || vm.Heap.Objs[hi4.v.ID].HostHooks[2] != del.v {
		t.Fatalf("expected delete hook stored: %v", err)
	}
	if err != nil || vm.Heap.Objs[hi3.v.ID].HostHooks[1] != set.v || vm.Heap.Objs[hi3.v.ID].HostHooks[2].Kind != KindUndef {
		t.Fatalf("unexpected HostItems: %v", err)
	}
	if got := ctx.FormatVal(hi3); got != "{}" {
		t.Fatalf("expected HostItems to format as ordinary, got %q", got)
	}
}

func TestArrayPushErrorBranches(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	arr := ctx.Array(nil)

	if ok, err := ctx.ArrayPush(Num(1), Num(2)); ok || err != nil {
		t.Fatal("expected primitive target to return (false, nil)")
	}
	if ok, err := ctx.ArrayPush(ValOf(ValueObj(ObjID(len(vm.Heap.Objs)+10))), Num(2)); ok || err != nil {
		t.Fatal("expected out-of-range target to return (false, nil)")
	}

	// Doomed array or doomed value.
	doomed := ctx.Array(nil)
	vm.Heap.Objs[doomed.v.ID].Freed = true
	if ok, err := ctx.ArrayPush(doomed, Num(1)); ok || err != nil {
		t.Fatal("expected doomed array to return (false, nil)")
	}
	doomedVal := ctx.Object()
	vm.Heap.Objs[doomedVal.v.ID].Freed = true
	if ok, err := ctx.ArrayPush(arr, doomedVal); ok || err != nil || len(vm.Heap.Objs[arr.v.ID].Items) != 0 {
		t.Fatal("expected doomed value to return (false, nil) without pushing")
	}

	// Frozen, sealed, and non-extensible arrays reject pushes.
	for _, flag := range []uint16{FlagFrozen, FlagSealed, FlagNonExtensible} {
		locked := ctx.Array(nil)
		vm.Heap.Objs[locked.v.ID].Flags |= flag
		ok, err := ctx.ArrayPush(locked, Num(1))
		if ok || err == nil || tstThrownText(t, ctx, err) != "TypeError: Cannot add property to non-extensible array" {
			t.Fatalf("expected flag %d to reject push, got %v", flag, err)
		}
	}

	// Circular reference.
	ok, err := ctx.ArrayPush(arr, arr)
	if ok || err == nil || tstThrownText(t, ctx, err) != "TypeError: Circular reference in Array.push result" {
		t.Fatalf("expected circular rejection, got %v", err)
	}

	// Pushing a non-circular object succeeds, shading it during marking and charging the heap meter.
	obj := ctx.Object()
	vm.HeapMeter = &HeapMeter{Limit: 1 << 30}
	vm.GCStart()
	before := vm.HeapMeter.Charged
	ok, err = ctx.ArrayPush(arr, obj)
	if !ok || err != nil || !vm.Heap.Objs[obj.v.ID].Marked {
		t.Fatalf("expected push to succeed and shade value: %v %v", ok, err)
	}
	if vm.HeapMeter.Charged-before != 16 {
		t.Fatalf("expected 16 bytes charged per element, got %d", vm.HeapMeter.Charged-before)
	}
	if items := vm.Heap.Objs[arr.v.ID].Items; len(items) != 1 || items[0] != obj.v {
		t.Fatal("expected pushed element appended")
	}

	// Fatal VM.
	vm.Fatal = &Diagnostic{Message: "dead"}
	ok, err = ctx.ArrayPush(arr, Num(1))
	if tv, isThrown := ThrownVal(err); ok || !isThrown || !tv.IsUndefined() {
		t.Fatal("expected fatal VM to throw undefined")
	}
}

func TestGetSetIndexWithAccessorsAndMeter(t *testing.T) {
	limit := uint64(1 << 30)
	vm := NewVM(Limits{MaxHeapBytes: &limit})
	ctx := NewHostCtx(vm, nil)
	obj := ctx.Object()
	o := ObjID(obj.v.ID)

	var setterThis Value
	var setterArg Value
	getter := tstNative(vm, "g", func(_ *VM, this Value, _ []Value) (Value, *Value) {
		if this != obj.v {
			t.Error("expected getter receiver to be the object")
		}
		return ValueNum(11), nil
	})
	setter := tstNative(vm, "s", func(_ *VM, this Value, args []Value) (Value, *Value) {
		setterThis, setterArg = this, args[0]
		return ValueUndef(), nil
	})
	thrower := tstThrower(vm, "accessor boom")
	add := func(key string, flags uint8, g, s Val) {
		vm.Heap.Objs[o].Props = append(vm.Heap.Objs[o].Props, Prop{Key: vm.Atoms.Intern(key), Flags: flags | PropAccessor, Getter: g.v, Setter: s.v})
	}
	add("acc", PropEnumerable, getter, setter)
	add("bad", PropEnumerable, thrower, thrower)
	add("ro", PropEnumerable, getter, Undefined())
	add("wo", PropEnumerable, Undefined(), setter)
	add("7", PropEnumerable, getter, setter)

	if v, err := ctx.Get(obj, "acc"); err != nil || v.v.Num != 11 {
		t.Fatalf("expected getter result, got %v %v", v, err)
	}
	if v, err := ctx.Get(obj, "wo"); err != nil || !v.IsUndefined() {
		t.Fatal("expected setter-only accessor to read as undefined")
	}
	if _, err := ctx.Get(obj, "bad"); err == nil || tstThrownText(t, ctx, err) != "Error: accessor boom" {
		t.Fatal("expected throwing getter to propagate")
	}
	if _, err := ctx.Get(Undefined(), "x"); err == nil || !strings.Contains(tstThrownText(t, ctx, err), "Cannot read properties of undefined") {
		t.Fatal("expected Get on undefined to throw")
	}
	if v, err := ctx.Get(Num(1), "x"); err != nil || !v.IsUndefined() {
		t.Fatal("expected Get on primitive number to be undefined")
	}

	if err := ctx.Set(obj, "acc", Num(5)); err != nil || setterThis != obj.v || setterArg.Num != 5 {
		t.Fatalf("expected setter invoked with receiver and value, err=%v", err)
	}
	if err := ctx.Set(obj, "bad", Num(5)); err == nil || tstThrownText(t, ctx, err) != "Error: accessor boom" {
		t.Fatal("expected throwing setter to propagate")
	}
	if err := ctx.Set(obj, "ro", Num(5)); err == nil || !strings.Contains(tstThrownText(t, ctx, err), "only a getter") {
		t.Fatal("expected getter-only Set to throw")
	}
	if err := ctx.Set(Num(1), "x", Num(5)); err == nil {
		t.Fatal("expected Set on primitive to throw")
	}

	// GetIndex/SetIndex route integer keys through accessors on ordinary objects.
	setterArg = Value{}
	if v, err := ctx.GetIndex(obj, 7); err != nil || v.v.Num != 11 {
		t.Fatalf("expected indexed getter, got %v %v", v, err)
	}
	if err := ctx.SetIndex(obj, 7, Num(9)); err != nil || setterArg.Num != 9 {
		t.Fatalf("expected indexed setter, err=%v", err)
	}
	if _, err := ctx.GetIndex(Num(1), 0); err == nil {
		t.Fatal("expected GetIndex on primitive to throw")
	}
	if err := ctx.SetIndex(Null(), 0, Num(1)); err == nil {
		t.Fatal("expected SetIndex on primitive to throw")
	}
	add("8", PropEnumerable, thrower, thrower)
	if _, err := ctx.GetIndex(obj, 8); err == nil {
		t.Fatal("expected throwing indexed getter to propagate")
	}
	if err := ctx.SetIndex(obj, 8, Num(1)); err == nil {
		t.Fatal("expected throwing indexed setter to propagate")
	}
	frozenArr := ctx.Array([]Val{Num(1)})
	ctx.Freeze(frozenArr)
	if err := ctx.SetIndex(frozenArr, 0, Num(2)); err == nil {
		t.Fatal("expected SetIndex on frozen array to throw")
	}

	// HeapMeter: new atoms cost 2 bytes per UTF-8 byte and new properties cost 32 bytes.
	plain := ctx.Object()
	before := vm.HeapMeter.Charged
	if err := ctx.Set(plain, "zz", Num(1)); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if got := vm.HeapMeter.Charged - before; got != 2*2+32 {
		t.Fatalf("expected 36 bytes charged for new atom + prop, got %d", got)
	}
	before = vm.HeapMeter.Charged
	if err := ctx.Set(plain, "zz", Num(2)); err != nil || vm.HeapMeter.Charged != before {
		t.Fatal("expected overwrite of existing prop with existing atom to charge nothing")
	}
	other := ctx.Object()
	before = vm.HeapMeter.Charged
	_ = ctx.Set(other, "zz", Num(3))
	if vm.HeapMeter.Charged-before != 32 {
		t.Fatal("expected existing atom to charge only the property")
	}
	before = vm.HeapMeter.Charged
	if _, err := ctx.Get(plain, "fresh-key"); err != nil || vm.HeapMeter.Charged-before != uint64(2*len("fresh-key")) {
		t.Fatal("expected Get of new key to charge atom bytes")
	}

	// Invalid UTF-8 keys are normalized before interning (and charged by normalized length).
	before = vm.HeapMeter.Charged
	if err := ctx.Set(plain, "\xff", Num(4)); err != nil {
		t.Fatalf("Set with marked key failed: %v", err)
	}
	if vm.HeapMeter.Charged-before != uint64(2*len("\uFFFD"))+32 {
		t.Fatalf("expected charge for normalized key, got %d", vm.HeapMeter.Charged-before)
	}
	if v, err := ctx.Get(plain, "\uFFFD"); err != nil || v.v.Num != 4 {
		t.Fatal("expected marked key to be stored under its normalized text")
	}

	// Without a heap meter nothing is charged and nothing panics.
	vm2 := NewVM(Limits{})
	ctx2 := NewHostCtx(vm2, nil)
	if err := ctx2.Set(ctx2.Object(), "k", Num(1)); err != nil || vm2.HeapMeter != nil {
		t.Fatal("expected Set without heap meter to succeed")
	}
}

func TestHostCtxCallArgsAndFatal(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	var gotArgs []Value
	var gotThis Value
	fn := tstNative(vm, "sum", func(_ *VM, this Value, args []Value) (Value, *Value) {
		gotThis = this
		gotArgs = append([]Value(nil), args...)
		var s float64
		for _, a := range args {
			s += a.Num
		}
		return ValueNum(s), nil
	})
	for _, n := range []int{0, 8, 9, 12} {
		args := make([]Val, n)
		want := 0.0
		for i := range args {
			args[i] = Num(float64(i + 1))
			want += float64(i + 1)
		}
		res, err := ctx.Call(fn, Num(42), args)
		if err != nil || res.v.Num != want || len(gotArgs) != n || gotThis.Num != 42 {
			t.Fatalf("n=%d: unexpected call result %v err=%v args=%d", n, res, err, len(gotArgs))
		}
		for i := range gotArgs {
			if gotArgs[i].Num != float64(i+1) {
				t.Fatalf("n=%d: argument %d mismatch", n, i)
			}
		}
	}
	if ctx.span == nil {
		t.Fatal("expected host span resumed after Call")
	}
	if _, err := ctx.Call(Num(1), Undefined(), nil); err == nil || tstThrownText(t, ctx, err) != "TypeError: Value is not a function" {
		t.Fatal("expected calling a non-function to throw")
	}
	thrown := tstThrower(vm, "inner")
	if _, err := ctx.Call(thrown, Undefined(), nil); err == nil || tstThrownText(t, ctx, err) != "Error: inner" {
		t.Fatal("expected thrown error to propagate")
	}
	vm.Fatal = &Diagnostic{Message: "dead"}
	calls := len(gotArgs)
	gotArgs = nil
	if _, err := ctx.Call(fn, Undefined(), []Val{Num(1)}); err == nil || gotArgs != nil {
		t.Fatal("expected Call on fatal VM to throw without invoking")
	} else if tv, _ := ThrownVal(err); !tv.IsUndefined() {
		t.Fatal("expected fatal Call to throw undefined")
	}
	_ = calls
}

func TestHostCtxEvalErrors(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	if _, err := ctx.EvalModule("SYNTAX_ERROR: oops", "bad.js"); err == nil || tstThrownText(t, ctx, err) != "SyntaxError: oops" {
		t.Fatal("expected SyntaxError with trimmed message")
	}
	if _, err := ctx.EvalModule("THROW: rt boom", "t.js"); err == nil || tstThrownText(t, ctx, err) != "Error: rt boom" {
		t.Fatal("expected runtime throw from module")
	}
	if v, err := ctx.EvalModule("RETURN_NUM: 3", "n.js"); err != nil || v.v.Num != 3 {
		t.Fatal("expected numeric module result")
	}
	limit := 3
	vm.Limits.MaxSourceBytes = &limit
	if _, err := ctx.EvalModule("RETURN_NUM: 3", "n.js"); err == nil || !strings.HasPrefix(tstThrownText(t, ctx, err), "SyntaxError: Source exceeds max_source_bytes") {
		t.Fatal("expected source limit SyntaxError")
	}
	vm.Limits.MaxSourceBytes = nil
	if _, err := ctx.EvalCompiled(nil); err == nil || tstThrownText(t, ctx, err) != "TypeError: nil module" {
		t.Fatal("expected nil module TypeError")
	}
	mod := &CompiledModule{Name: "c", Entry: func(v *VM) (Value, *Value) { return v.StringOfStr("compiled"), nil }}
	if v, err := ctx.EvalCompiled(mod); err != nil || ctx.FormatVal(v) != "compiled" {
		t.Fatal("expected compiled module result")
	}

	vm.Fatal = &Diagnostic{Message: "dead"}
	if !ctx.IsFatal() {
		t.Fatal("expected IsFatal")
	}
	if _, err := ctx.EvalModule("RETURN_NUM: 1", "x.js"); err == nil {
		t.Fatal("expected EvalModule on fatal VM to throw")
	}
	loaded := len(vm.LoadedModules)
	if _, err := ctx.EvalCompiled(mod); err == nil || len(vm.LoadedModules) != loaded {
		t.Fatal("expected EvalCompiled on fatal VM to throw without loading")
	}
}

func TestFreezeAndIsFrozenEdgeCases(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	if ctx.Freeze(Num(1)) || ctx.IsFrozen(Num(1)) {
		t.Fatal("expected primitives not freezable")
	}
	oob := ValOf(ValueObj(ObjID(len(vm.Heap.Objs) + 5)))
	if ctx.Freeze(oob) || ctx.IsFrozen(oob) {
		t.Fatal("expected out-of-range ids not freezable")
	}
	doomed := ctx.Object()
	vm.Heap.Objs[doomed.v.ID].Flags |= FlagFrozen
	vm.Heap.Objs[doomed.v.ID].Freed = true
	if ctx.Freeze(doomed) || ctx.IsFrozen(doomed) {
		t.Fatal("expected doomed objects not freezable or frozen")
	}
	ns := ctx.Object()
	vm.Heap.Objs[ns.v.ID].Flags |= FlagNamespace
	if ctx.Freeze(ns) || ctx.IsFrozen(ns) {
		t.Fatal("expected namespaces not freezable")
	}
	// Non-empty ArrayBuffer views without indexed elements are freezable; non-empty typed arrays are not.
	p := vm.ObjectProto
	ab := ValOf(ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjBytes, Bytes: &BytesData{Elem: ElemArrayBuffer, Len: 4, Buf: make([]byte, 4)}})))
	if !ctx.Freeze(ab) {
		t.Fatal("expected ArrayBuffer to be freezable")
	}
	i32 := ValOf(ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjBytes, Bytes: &BytesData{Elem: ElemInt32, Len: 1, Buf: make([]byte, 4)}})))
	if ctx.Freeze(i32) || ctx.IsFrozen(i32) {
		t.Fatal("expected non-empty Int32Array not freezable")
	}
	nilBytes := ValOf(ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjBytes})))
	if !ctx.Freeze(nilBytes) {
		t.Fatal("expected bytes object without backing data to be freezable")
	}

	// Freeze sets all integrity flags and strips writable/configurable bits but keeps enumerable.
	obj := ctx.Object()
	_ = ctx.Set(obj, "a", Num(1))
	if !ctx.Freeze(obj) || !ctx.IsFrozen(obj) {
		t.Fatal("expected Freeze to succeed")
	}
	o := vm.Heap.Objs[obj.v.ID]
	if o.Flags&(FlagFrozen|FlagSealed|FlagNonExtensible) != FlagFrozen|FlagSealed|FlagNonExtensible {
		t.Fatal("expected frozen, sealed, and non-extensible flags")
	}
	if o.Props[0].Flags != PropEnumerable {
		t.Fatalf("expected only enumerable bit to remain, got %b", o.Props[0].Flags)
	}
	if !ctx.Freeze(obj) {
		t.Fatal("expected re-freezing to succeed")
	}

	other := ctx.Object()
	vm.Fatal = &Diagnostic{Message: "dead"}
	if ctx.Freeze(other) || ctx.IsFrozen(other) {
		t.Fatal("expected Freeze to fail on fatal VM")
	}
	if !ctx.IsFrozen(obj) {
		t.Fatal("expected IsFrozen to still report previously frozen objects on fatal VM")
	}
}

func TestGetSetGlobalEdgeCases(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	builtinCalls, hostCalls := 0, 0
	vm.BuiltinGlobals["Lazy"] = func(v *VM) Value { builtinCalls++; return ValueNum(1) }
	vm.HostGlobals["Host"] = func(v *VM) Value { hostCalls++; return ValueNum(2) }
	vm.BuiltinGlobals["Both"] = func(v *VM) Value { builtinCalls++; return ValueNum(3) }
	vm.HostGlobals["Both"] = func(v *VM) Value { hostCalls++; return ValueNum(4) }
	vm.BuiltinGlobals["\xffodd"] = func(v *VM) Value { t.Error("marked names must not trigger lazy init"); return ValueUndef() }

	if v, err := ctx.GetGlobal("Missing"); err != nil || !v.IsUndefined() {
		t.Fatal("expected missing global to be undefined")
	}
	for i := 0; i < 2; i++ {
		if v, _ := ctx.GetGlobal("Lazy"); v.v.Num != 1 {
			t.Fatal("expected lazy builtin value")
		}
		if v, _ := ctx.GetGlobal("Host"); v.v.Num != 2 {
			t.Fatal("expected lazy host value")
		}
	}
	if builtinCalls != 1 || hostCalls != 1 {
		t.Fatalf("expected lazy inits to run once, builtin=%d host=%d", builtinCalls, hostCalls)
	}
	// Host globals override a builtin with the same name once, then stay resolved.
	if v, _ := ctx.GetGlobal("Both"); v.v.Num != 4 {
		t.Fatal("expected host global to win over builtin")
	}
	if v, _ := ctx.GetGlobal("Both"); v.v.Num != 4 || builtinCalls != 2 || hostCalls != 2 {
		t.Fatalf("expected Both resolved once, builtin=%d host=%d", builtinCalls, hostCalls)
	}
	if v, _ := ctx.GetGlobal("\xffodd"); !v.IsUndefined() {
		t.Fatal("expected marked global name to skip lazy init")
	}

	// Custom globals are not clobbered by lazy builtins or (once resolved) host globals.
	vm.BuiltinGlobals["Custom"] = func(v *VM) Value { t.Error("builtin must not clobber custom"); return ValueUndef() }
	vm.HostGlobals["Mine"] = func(v *VM) Value { t.Error("host must not clobber resolved global"); return ValueUndef() }
	if err := ctx.SetGlobal("Custom", Num(10)); err != nil {
		t.Fatalf("SetGlobal failed: %v", err)
	}
	if err := ctx.SetGlobal("Mine", Num(11)); err != nil {
		t.Fatalf("SetGlobal failed: %v", err)
	}
	if v, _ := ctx.GetGlobal("Custom"); v.v.Num != 10 {
		t.Fatal("expected custom global retained")
	}
	if v, _ := ctx.GetGlobal("Mine"); v.v.Num != 11 {
		t.Fatal("expected resolved global retained")
	}

	// A mapped-but-unresolved global is re-resolved from host globals.
	key := vm.Atoms.Intern("Fresh")
	vm.GlobalMap[key] = ValueNum(0)
	vm.HostGlobals["Fresh"] = func(v *VM) Value { return ValueNum(99) }
	if v, _ := ctx.GetGlobal("Fresh"); v.v.Num != 99 {
		t.Fatal("expected unresolved mapped global to be resolved from host")
	}

	// GlobalNames sync: compiled slots are updated; names beyond the slot table are ignored.
	xa, ya := vm.Atoms.Intern("gx"), vm.Atoms.Intern("gy")
	vm.GlobalNames = []Atom{xa, ya, xa}
	vm.Globals = []Value{ValueUndef(), ValueUndef()}
	if err := ctx.SetGlobal("gx", Num(1)); err != nil {
		t.Fatalf("SetGlobal failed: %v", err)
	}
	if err := ctx.SetGlobal("gy", Num(2)); err != nil {
		t.Fatalf("SetGlobal failed: %v", err)
	}
	if vm.Globals[0].Num != 1 || vm.Globals[1].Num != 2 {
		t.Fatalf("expected compiled global slots updated, got %+v", vm.Globals)
	}

	// Doomed values are ignored; during marking set values are shaded.
	doomed := ctx.Object()
	vm.Heap.Objs[doomed.v.ID].Freed = true
	if err := ctx.SetGlobal("Doomed", doomed); err != nil {
		t.Fatalf("expected nil for doomed SetGlobal, got %v", err)
	}
	if _, ok := vm.GlobalMap[vm.Atoms.Intern("Doomed")]; ok {
		t.Fatal("expected doomed value not to be stored")
	}
	obj := ctx.Object()
	vm.GCStart()
	if err := ctx.SetGlobal("Shaded", obj); err != nil || !vm.Heap.Objs[obj.v.ID].Marked {
		t.Fatal("expected SetGlobal to shade value during marking")
	}

	vm.Fatal = &Diagnostic{Message: "dead"}
	if _, err := ctx.GetGlobal("Lazy"); err == nil {
		t.Fatal("expected GetGlobal on fatal VM to throw")
	}
	if err := ctx.SetGlobal("Lazy", Num(1)); err == nil {
		t.Fatal("expected SetGlobal on fatal VM to throw")
	}
}

func TestForEachOwnFastAndSlowPaths(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	collect := func(o Val) ([]string, []Val, error) {
		var keys []string
		var vals []Val
		err := ctx.ForEachOwn(o, func(k string, v Val) error {
			keys = append(keys, k)
			vals = append(vals, v)
			return nil
		})
		return keys, vals, err
	}
	addProp := func(o Val, p Prop) {
		vm.Heap.Objs[o.v.ID].Props = append(vm.Heap.Objs[o.v.ID].Props, p)
	}

	// Non-objects and out-of-range ids are ignored.
	if keys, _, err := collect(Num(1)); keys != nil || err != nil {
		t.Fatal("expected primitives to be skipped")
	}
	if keys, _, err := collect(ValOf(ValueObj(ObjID(len(vm.Heap.Objs) + 3)))); keys != nil || err != nil {
		t.Fatal("expected out-of-range ids to be skipped")
	}

	// Fast path skips non-enumerable and symbol-keyed props.
	fast := ctx.Object()
	_ = ctx.Set(fast, "a", Num(1))
	addProp(fast, Prop{Key: vm.Atoms.Intern("hidden"), Flags: PropWritable, Val: ValueNum(2)})
	addProp(fast, Prop{Key: Atom(3), Flags: PropEnumerable, Val: ValueNum(3)})
	_ = ctx.Set(fast, "b", Num(4))
	keys, vals, err := collect(fast)
	if err != nil || strings.Join(keys, ",") != "a,b" || vals[1].v.Num != 4 {
		t.Fatalf("unexpected fast path keys %v err=%v", keys, err)
	}
	sentinel := errors.New("stop")
	n := 0
	if err := ctx.ForEachOwn(fast, func(string, Val) error { n++; return sentinel }); err != sentinel || n != 1 {
		t.Fatal("expected fast path to stop at the first callback error")
	}

	// Error objects use the fast path too; their own props are non-enumerable.
	if keys, _, _ := collect(ctx.TypeError("x")); len(keys) != 0 {
		t.Fatal("expected no enumerable keys on Error objects")
	}

	// Accessor forces the slow path and invokes the getter.
	getter := tstNative(vm, "g", func(*VM, Value, []Value) (Value, *Value) { return ValueNum(50), nil })
	acc := ctx.Object()
	_ = ctx.Set(acc, "plain", Num(1))
	addProp(acc, Prop{Key: vm.Atoms.Intern("hidden"), Flags: PropAccessor, Getter: getter.v})
	addProp(acc, Prop{Key: vm.Atoms.Intern("viaGet"), Flags: PropEnumerable | PropAccessor, Getter: getter.v})
	keys, vals, err = collect(acc)
	if err != nil || strings.Join(keys, ",") != "plain,viaGet" || vals[1].v.Num != 50 {
		t.Fatalf("unexpected accessor slow path keys %v vals %v err=%v", keys, vals, err)
	}
	n = 0
	if err := ctx.ForEachOwn(acc, func(string, Val) error { n++; return sentinel }); err != sentinel || n != 1 {
		t.Fatal("expected slow path to stop at the first callback error")
	}
	thrower := tstThrower(vm, "getter boom")
	bad := ctx.Object()
	addProp(bad, Prop{Key: vm.Atoms.Intern("boom"), Flags: PropEnumerable | PropAccessor, Getter: thrower.v})
	if _, _, err := collect(bad); err == nil || tstThrownText(t, ctx, err) != "Error: getter boom" {
		t.Fatal("expected throwing getter to propagate from slow path")
	}

	// Array-index keys and pending-stack flags force the slow path.
	idx := ctx.Object()
	_ = ctx.Set(idx, "5", Num(5))
	_ = ctx.Set(idx, "x", Num(6))
	if keys, _, _ := collect(idx); strings.Join(keys, ",") != "5,x" {
		t.Fatalf("unexpected index-key slow path %v", keys)
	}
	pend := ctx.Object()
	addProp(pend, Prop{Key: vm.Atoms.Intern("stack"), Flags: PropEnumerable | PropPendingStack, Val: ValueNum(1)})
	if keys, _, _ := collect(pend); strings.Join(keys, ",") != "stack" {
		t.Fatalf("unexpected pending-stack slow path %v", keys)
	}

	// Arrays: holes skipped, elements then props.
	arr := ctx.Array([]Val{Num(1), Num(2)})
	vm.Heap.Objs[arr.v.ID].Items = append(vm.Heap.Objs[arr.v.ID].Items, ValueUninit(), ValueNum(4))
	_ = ctx.Set(arr, "extra", Num(9))
	keys, vals, _ = collect(arr)
	if strings.Join(keys, ",") != "0,1,3,extra" || vals[2].v.Num != 4 {
		t.Fatalf("unexpected array keys %v", keys)
	}

	// Namespaces take the slow path.
	ns := ctx.Object()
	_ = ctx.Set(ns, "exp", Num(7))
	vm.Heap.Objs[ns.v.ID].Kind = ObjArguments
	vm.Heap.Objs[ns.v.ID].Flags |= FlagNamespace
	if keys, vals, err := collect(ns); err != nil || strings.Join(keys, ",") != "exp" || vals[0].v.Num != 7 {
		t.Fatalf("unexpected namespace keys %v", keys)
	}
}

func TestPushBoundedUTF8(t *testing.T) {
	var b strings.Builder
	pushBounded(&b, "abc\u20ac", 6) // exactly fits (3 + 3 bytes)
	if b.String() != "abc\u20ac" {
		t.Fatalf("expected exact fit without ellipsis, got %q", b.String())
	}
	b.Reset()
	pushBounded(&b, "abc\u20acd", 5) // cut falls inside the euro sign
	if b.String() != "abc..." {
		t.Fatalf("expected rune-boundary truncation, got %q", b.String())
	}
	b.Reset()
	pushBounded(&b, "\u20ac\u20ac", 4)
	if b.String() != "\u20ac..." {
		t.Fatalf("expected truncation after first rune, got %q", b.String())
	}
	b.Reset()
	pushBounded(&b, "\u20ac", 2) // no full rune fits
	if b.String() != "..." {
		t.Fatalf("expected only ellipsis, got %q", b.String())
	}
	b.Reset()
	b.WriteString("xyz")
	pushBounded(&b, "more", 3) // already at capacity
	if b.String() != "xyz" {
		t.Fatalf("expected no write at capacity, got %q", b.String())
	}
	b.Reset()
	b.WriteString("xy")
	pushBounded(&b, "abcd", 4)
	if b.String() != "xyab..." {
		t.Fatalf("expected truncation relative to existing length, got %q", b.String())
	}
}

func TestFormatValReadonlyEdgeCases(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)
	fmtv := func(v Value) string { return FormatValReadonly(vm, v) }
	p := vm.ObjectProto
	alloc := func(o Obj) Value { return ValueObj(vm.Alloc(o)) }
	prop := func(key string, v Value) Prop {
		return Prop{Key: vm.Atoms.Intern(key), Flags: PropEnumerable | PropWritable, Val: v}
	}

	// Primitives, symbols, bigints, and unknown kinds.
	vm.BigInts = []string{"123", strings.Repeat("9", formatMaxLen+10)}
	cases := []struct {
		name string
		v    Value
		want string
	}{
		{"uninit", ValueUninit(), "undefined"},
		{"unknown", Value{Kind: 99}, "undefined"},
		{"inf", ValueNum(math.Inf(1)), "Infinity"},
		{"neginf", ValueNum(math.Inf(-1)), "-Infinity"},
		{"negzero", ValueNum(math.Copysign(0, -1)), "0"},
		{"frac", ValueNum(1.5), "1.5"},
		{"sym", ValueSym(2), "Symbol(2)"},
		{"big", ValueBig(0), "123n"},
		{"big missing", ValueBig(50), "0n"},
		{"nested big/sym/bool/null/undef", vm.NewArray([]Value{ValueBig(0), ValueSym(1), ValueBool(true), ValueBool(false), ValueNull(), ValueUndef(), ValueNum(-2)}),
			"[123n, Symbol(1), true, false, null, undefined, -2]"},
		{"empty array", vm.NewArray(nil), "[]"},
		{"holes", vm.NewArray([]Value{ValueNum(1), ValueUninit(), ValueNum(3)}), "[1, , 3]"},
		{"sparse", alloc(Obj{Kind: ObjArray, Flags: FlagSparse, Items: []Value{ValueNum(1)}}), "[1, ...]"},
		{"empty sparse", alloc(Obj{Kind: ObjArray, Flags: FlagSparse}), "[...]"},
		{"empty object", ValueObj(vm.NewObject()), "{}"},
		{"quoted", alloc(Obj{Kind: ObjOrdinary, Props: []Prop{prop("s", vm.StringOfStr("q\"b\\s\n\r\t\u00e9"))}}), "{ s: \"q\\\"b\\\\s\\n\\r\\t\u00e9\" }"},
		{"getter", alloc(Obj{Kind: ObjOrdinary, Props: []Prop{{Key: vm.Atoms.Intern("g"), Flags: PropEnumerable | PropAccessor}}}), "{ g: [Getter] }"},
		{"hidden props", alloc(Obj{Kind: ObjOrdinary, Props: []Prop{{Key: vm.Atoms.Intern("h"), Val: ValueNum(1)}, {Key: Atom(2), Flags: PropEnumerable, Val: ValueNum(2)}, prop("v", ValueNum(3))}}), "{ v: 3 }"},
		{"arguments", alloc(Obj{Kind: ObjArguments, Props: []Prop{prop("0", ValueNum(1))}}), "{ 0: 1 }"},
		{"two props", alloc(Obj{Kind: ObjOrdinary, Props: []Prop{prop("a", ValueNum(1)), prop("b", ValueNull())}}), "{ a: 1, b: null }"},
		{"named closure", alloc(Obj{Kind: ObjClosure, Closure: &ClosureData{Proto: &FuncProto{Name: vm.Atoms.Intern("foo")}}}), "[Function: foo]"},
		{"anon closure", alloc(Obj{Kind: ObjClosure, Closure: &ClosureData{}}), "[Function (anonymous)]"},
		{"nil closure", alloc(Obj{Kind: ObjClosure}), "[Function (anonymous)]"},
		{"nil native", alloc(Obj{Kind: ObjNative}), "[Function (anonymous)]"},
		{"bound", alloc(Obj{Kind: ObjBound}), "[Function (bound)]"},
		{"date", alloc(Obj{Kind: ObjDate, DateMs: 1234}), "Date(1234)"},
		{"date zero", alloc(Obj{Kind: ObjDate}), "Date(0)"},
		{"invalid date", alloc(Obj{Kind: ObjDate, DateMs: math.NaN()}), "Invalid Date"},
		{"regexp", alloc(Obj{Kind: ObjRegExp, RegExp: &RegExpData{Source: "a+", Flags: ""}}), "/a+/"},
		{"nil regexp", alloc(Obj{Kind: ObjRegExp}), ""},
		{"map", alloc(Obj{Kind: ObjMap}), "Map(0)"},
		{"set", alloc(Obj{Kind: ObjSet, MapLive: 7}), "Set(7)"},
		{"weakmap", alloc(Obj{Kind: ObjWeakMap}), "WeakMap { <items unknown> }"},
		{"weakset", alloc(Obj{Kind: ObjWeakSet}), "WeakSet { <items unknown> }"},
		{"promise", alloc(Obj{Kind: ObjPromise}), "[Promise]"},
		{"arraybuffer", alloc(Obj{Kind: ObjBytes, Bytes: &BytesData{Elem: ElemArrayBuffer, Len: 4}}), "ArrayBuffer(4)"},
		{"dataview", alloc(Obj{Kind: ObjBytes, Bytes: &BytesData{Elem: ElemDataView, Len: 2}}), "DataView(2)"},
		{"float64", alloc(Obj{Kind: ObjBytes, Bytes: &BytesData{Elem: ElemFloat64, Len: 1}}), "Float64Array(1)"},
		{"unknown bytes", alloc(Obj{Kind: ObjBytes, Bytes: &BytesData{Elem: 77, Len: 0}}), "Bytes(0)"},
		{"nil bytes", alloc(Obj{Kind: ObjBytes}), "[Object]"},
		{"unknown kind", alloc(Obj{Kind: 200}), "[Object]"},
		{"oob object", ValueObj(ObjID(1 << 30)), "[Object]"},
	}
	for _, tc := range cases {
		if got := fmtv(tc.v); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}

	// Very long BigInt is truncated without a trailing 'n', both top-level and nested.
	if got := fmtv(ValueBig(1)); !strings.HasSuffix(got, "...") || strings.HasSuffix(got, "n") {
		t.Fatalf("unexpected long BigInt formatting suffix: %q", got[len(got)-5:])
	}
	if got := fmtv(vm.NewArray([]Value{ValueBig(1)})); strings.HasSuffix(got, "n]") {
		t.Fatal("expected nested long BigInt to be truncated without 'n'")
	}

	// Errors: custom, missing, empty name and message.
	mkErr := func(proto *ObjID, props ...Prop) Value { return alloc(Obj{Kind: ObjError, Proto: proto, Props: props}) }
	nameP := func(v Value) Prop { return Prop{Key: vm.Names.Name, Flags: PropWritable, Val: v} }
	msgP := func(v Value) Prop { return Prop{Key: vm.Names.Message, Flags: PropWritable, Val: v} }
	ep := vm.ErrorProto
	badProto := ObjID(1 << 30)
	errCases := []struct {
		name string
		v    Value
		want string
	}{
		{"custom", mkErr(&ep, nameP(vm.StringOfStr("MyErr")), msgP(vm.StringOfStr("m"))), "MyErr: m"},
		{"inherited name", mkErr(&ep, msgP(vm.StringOfStr("m"))), "Error: m"},
		{"missing name", mkErr(nil, msgP(vm.StringOfStr("m"))), "Error: m"},
		{"no name no message", mkErr(nil), "Error"},
		{"empty name", mkErr(nil, nameP(vm.StringOfStr("")), msgP(vm.StringOfStr("only msg"))), "only msg"},
		{"empty message", mkErr(&ep, msgP(vm.StringOfStr(""))), "Error"},
		{"empty both", mkErr(nil, nameP(vm.StringOfStr("")), msgP(vm.StringOfStr(""))), ""},
		{"undefined name", mkErr(nil, nameP(ValueUndef()), msgP(vm.StringOfStr("m"))), "Error: m"},
		{"numeric name/message", mkErr(nil, nameP(ValueNum(42)), msgP(ValueBool(true))), "42: true"},
		{"accessor name", mkErr(nil, Prop{Key: vm.Names.Name, Flags: PropAccessor}, msgP(vm.StringOfStr("m"))), "Error: m"},
		{"bad proto", mkErr(&badProto), "Error"},
		{"type error", vm.TypeErrorVal("t"), "TypeError: t"},
	}
	for _, tc := range errCases {
		if got := fmtv(tc.v); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
	if got := fmtv(alloc(Obj{Kind: ObjOrdinary, Props: []Prop{prop("e", vm.RangeErrorVal("r"))}})); got != "{ e: RangeError: r }" {
		t.Fatalf("unexpected nested error: %q", got)
	}

	// Self-referential error name does not recurse forever.
	selfErr := vm.Alloc(Obj{Kind: ObjError})
	vm.Heap.Objs[selfErr].Props = []Prop{nameP(ValueObj(selfErr))}
	if got := fmtv(ValueObj(selfErr)); got != "[Circular]" {
		t.Fatalf("unexpected self-referential error: %q", got)
	}

	// Circular refs vs. shared (non-circular) refs.
	selfArr := vm.NewArray(nil)
	vm.Heap.Objs[selfArr.ID].Items = []Value{selfArr}
	if got := fmtv(selfArr); got != "[[Circular]]" {
		t.Fatalf("unexpected circular array: %q", got)
	}
	shared := ValueObj(vm.NewObject())
	pair := alloc(Obj{Kind: ObjOrdinary, Props: []Prop{prop("a", shared), prop("b", shared)}})
	if got := fmtv(pair); got != "{ a: {}, b: {} }" {
		t.Fatalf("expected shared refs not to be marked circular, got %q", got)
	}

	// Max depth: 17 nested arrays print 16 brackets and an ellipsis.
	inner := vm.NewArray(nil)
	for i := 0; i < formatMaxDepth; i++ {
		inner = vm.NewArray([]Value{inner})
	}
	want := strings.Repeat("[", formatMaxDepth) + "..." + strings.Repeat("]", formatMaxDepth)
	if got := fmtv(inner); got != want {
		t.Fatalf("unexpected max depth output: %q", got)
	}
	shallow := vm.NewArray(nil)
	for i := 0; i < formatMaxDepth-1; i++ {
		shallow = vm.NewArray([]Value{shallow})
	}
	if got := fmtv(shallow); strings.Contains(got, "...") {
		t.Fatalf("expected depth %d to print fully, got %q", formatMaxDepth, got)
	}

	// Top-level strings are not quoted; long multi-byte strings truncate on a rune boundary.
	long := strings.Repeat("\u00e9", formatMaxLen) // 2 bytes each
	got := ctx.FormatVal(ctx.String("x" + long))
	if !strings.HasSuffix(got, "...") || !utf8.ValidString(got) || len(got) != formatMaxLen-1+3 {
		t.Fatalf("unexpected truncated string len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if got := ctx.FormatVal(ctx.String(strings.Repeat("a", formatMaxLen))); got != strings.Repeat("a", formatMaxLen) {
		t.Fatal("expected a string of exactly formatMaxLen to print without truncation")
	}

	// Quoted strings truncate with a closing quote; long arrays and objects truncate too.
	quoted := fmtv(vm.NewArray([]Value{vm.StringOfStr(strings.Repeat("b", formatMaxLen))}))
	if !strings.HasSuffix(quoted, "...\"]") {
		t.Fatalf("unexpected truncated quoted string suffix: %q", quoted[len(quoted)-8:])
	}
	many := make([]Value, 0, formatMaxLen)
	for i := 0; i < formatMaxLen; i++ {
		many = append(many, ValueNum(1))
	}
	if got := fmtv(vm.NewArray(many)); !strings.HasSuffix(got, ", ...]") || len(got) > formatMaxLen+8 {
		t.Fatalf("unexpected truncated array suffix/len %d", len(got))
	}
	bigObj := vm.NewObject()
	for i := 0; i < formatMaxLen/4; i++ {
		vm.Heap.Objs[bigObj].Props = append(vm.Heap.Objs[bigObj].Props, prop("k"+strconv.Itoa(i), ValueNum(1)))
	}
	if got := fmtv(ValueObj(bigObj)); !strings.HasSuffix(got, ", ... }") && !strings.HasSuffix(got, "}") {
		t.Fatalf("unexpected truncated object suffix: %q", got[len(got)-10:])
	} else if len(got) > formatMaxLen+16 {
		t.Fatalf("expected bounded object output, got len %d", len(got))
	}
	longRe := alloc(Obj{Kind: ObjRegExp, RegExp: &RegExpData{Source: strings.Repeat("r", formatMaxLen), Flags: "g"}})
	if got := fmtv(longRe); strings.HasSuffix(got, "/g") || !strings.HasSuffix(got, "...") {
		t.Fatal("expected long RegExp source to truncate before flags")
	}
	longName := alloc(Obj{Kind: ObjNative, Native: &NativeData{Name: vm.Atoms.Intern(strings.Repeat("n", formatMaxLen))}})
	if got := fmtv(longName); !strings.HasSuffix(got, "...]") {
		t.Fatal("expected long function name to truncate")
	}
	_ = p
}
