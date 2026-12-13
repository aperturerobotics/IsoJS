package sessions

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	formatMaxDepth = 16
	formatMaxLen   = 4096
	maxProtoHops   = 64
)

// ThrownVal extracts the thrown JavaScript Val from err if it is a *ThrownError.
func ThrownVal(err error) (Val, bool) {
	var te *ThrownError
	if errors.As(err, &te) {
		return te.Val, true
	}
	return Val{}, false
}

// Session is a durable run kept alive to call exported functions across invocations
// and save/restore its state via snapshots.
type Session struct {
	program *Program
}

// StartSession creates a new durable Session by running code under rt and options.
func (rt *Runtime) StartSession(code Code, opts ProgramOptions) (*Session, Outcome) {
	// Initialize the program and promote any startup error to a sticky fatal failure.
	program := NewProgram(rt, code, opts, false)
	vm := program.sessionVM()
	if vm.Fatal != nil {
		return &Session{program: program}, Outcome{
			Err:      vm.Fatal,
			Logs:     vm.TakeLogs(),
			Metadata: cloneMetadata(vm.Host.Metadata),
		}
	}

	// Return the session along with its initial exported outcome.
	exports := ValueUndef()
	if vm.Session != nil && vm.Session.Exports != nil {
		exports = *vm.Session.Exports
	}
	return &Session{program: program}, Outcome{
		Value:    ValueToData(vm, exports),
		Logs:     vm.TakeLogs(),
		Metadata: cloneMetadata(vm.Host.Metadata),
	}
}

// RestoreSession rebuilds a durable Session from a previously captured Snapshot.
func (rt *Runtime) RestoreSession(state *Snapshot) (*Session, error) {
	// Validate snapshot presence and build compatibility before reconstructing VM state.
	if state == nil {
		return nil, &SnapshotError{Message: "snapshot is nil"}
	}
	program := NewProgram(rt, Code{}, ProgramOptions{}, false)
	vm := program.sessionVM()
	if state.buildID != "" && state.buildID != vm.BuildID {
		return nil, &SnapshotError{Message: fmt.Sprintf("build_id mismatch: got %q, want %q", state.buildID, vm.BuildID)}
	}

	// Restore exports, bytecode hash, loaded modules, and globals.
	exp := state.exports
	vm.Session.Exports = &exp
	vm.BytecodeHash = state.bytecodeHash
	vm.LoadedModules = append([]*CompiledModule(nil), state.modules...)
	for k, v := range state.globals {
		atom := vm.Atoms.Intern(k)
		vm.GlobalMap[atom] = v
	}
	return &Session{program: program}, nil
}

// Call invokes the exported function named name with args and the exports object as this.
func (s *Session) Call(name string, args []Data) Outcome {
	return s.program.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return callSessionExport(vm, name, args)
	})
}

// EvalCompiled merges a precompiled module into this session and executes it synchronously.
func (s *Session) EvalCompiled(module *CompiledModule) Outcome {
	return s.program.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return evalCompiledInSession(vm, module)
	})
}

// EvalModule compiles source as a named module and executes it in this session.
func (s *Session) EvalModule(source, name string) Outcome {
	return s.program.evalModule(source, name)
}

// Save captures the session's current state as a Snapshot for later restoration.
func (s *Session) Save() (*Snapshot, error) {
	vm := s.program.sessionVM()
	if vm == nil {
		return nil, &SuspendError{Refusal: RefusalSessionFailed, Message: "session has no active VM"}
	}
	return Capture(vm, vm.BuildID, vm.BytecodeHash)
}

// IsFatal reports whether the session has terminated with a fatal error.
func (s *Session) IsFatal() bool {
	vm := s.program.sessionVM()
	return vm == nil || vm.Fatal != nil
}

// AllocatedBytes returns a breakdown of approximate heap and VM-table bytes for this session.
func (s *Session) AllocatedBytes() AllocatedBytes {
	seen := make(map[uintptr]struct{})
	return s.AllocatedBytesDedup(seen)
}

// AllocatedBytesDedup returns approximate bytes, deduplicating shared structures against seenShared.
func (s *Session) AllocatedBytesDedup(seenShared map[uintptr]struct{}) AllocatedBytes {
	vm := s.program.sessionVM()
	if vm == nil {
		return AllocatedBytes{}
	}
	return vm.AllocatedBytesDedup(seenShared)
}

func callSessionExport(vm *VM, name string, args []Data) (Value, *Value) {
	// Resolve the exported function (handling getters) on the session's exports object.
	exports := ValueUndef()
	if vm.Session != nil && vm.Session.Exports != nil {
		exports = *vm.Session.Exports
	}
	key := vm.Atoms.Intern(ExternalText(name))
	var read ReadResult
	if exports.Kind == KindObj {
		var errVal *Value
		read, errVal = vm.OpRead(exports, key)
		if errVal != nil {
			return ValueUndef(), errVal
		}
	} else {
		read = ReadResult{Val: ValueUndef()}
	}

	// Evaluate getter if needed, then verify the resolved target is callable.
	target := read.Val
	if read.IsGetter {
		var errVal *Value
		target, errVal = vm.Call(read.Val, exports, nil)
		if errVal != nil {
			return ValueUndef(), errVal
		}
	}
	if !vm.IsCallable(target) {
		errVal := vm.TypeErrorVal(fmt.Sprintf("The session has no function %s.", name))
		return ValueUndef(), &errVal
	}

	// Convert host arguments and invoke the target with exports as receiver.
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = DataToValue(vm, a)
	}
	return vm.Call(target, exports, vals)
}

func evalCompiledInSession(vm *VM, module *CompiledModule) (Value, *Value) {
	// Load the module's entry prototype and execute its closure synchronously.
	idx, errVal := vm.LoadModule(module)
	if errVal != nil {
		return ValueUndef(), errVal
	}
	entry := makeModuleEntry(vm, idx)
	return vm.Call(entry, ValueUndef(), nil)
}

func makeModuleEntry(vm *VM, entryIdx int) Value {
	// Wrap the compiled entry prototype in a closure object with no receiver.
	proto := vm.Protos[entryIdx]
	fp := vm.FunctionProto
	id := vm.Alloc(Obj{
		Proto:   &fp,
		Kind:    ObjClosure,
		Closure: &ClosureData{Proto: proto, This: ValueUndef()},
	})
	return ValueObj(id)
}

// ---------- Direct host functions ----------

// ValOf wraps an internal Value, normalizing uninitialized slots to undefined.
func ValOf(v Value) Val {
	if v.Kind == KindUninit {
		v = ValueUndef()
	}
	return Val{v: v}
}

// Undefined returns the JavaScript undefined value.
func Undefined() Val { return ValOf(ValueUndef()) }

// Null returns the JavaScript null value.
func Null() Val { return ValOf(ValueNull()) }

// Bool returns a JavaScript boolean value.
func Bool(b bool) Val { return ValOf(ValueBool(b)) }

// Num returns a JavaScript number value.
func Num(n float64) Val { return ValOf(ValueNum(n)) }

// DirectFn is the signature of a zero-copy direct host function.
type DirectFn func(ctx *HostCtx, args Args) (Val, error)

// CallDirect invokes a direct host function with host-span and sync-call accounting.
func CallDirect(vm *VM, f DirectFn, this Value, args []Value, label string) (Value, *Value) {
	// Enter sync tracking if labeled, run f inside HostCtx, and restore host span on exit.
	watched := label != ""
	if watched {
		callID := vm.Host.NextCall()
		vm.Host.EnterSync(callID, label)
	}
	span := vm.HostSpan()
	ctx := NewHostCtx(vm, span)
	res, err := f(ctx, NewArgs(this, args))
	vm.EndHostSpan(ctx.span)
	if watched {
		vm.Host.LeaveSync()
	}

	// Convert returned errors into thrown VM values.
	if err != nil {
		if tv, ok := ThrownVal(err); ok {
			ev := tv.v
			return ValueUndef(), &ev
		}
		ev := vm.MakeError(vm.ErrorProto, err.Error())
		return ValueUndef(), &ev
	}
	return res.v, nil
}

// ---------- Readonly value formatting ----------

// FormatValReadonly safely formats v without executing JS or mutating VM state.
func FormatValReadonly(vm *VM, v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "null"
	case KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case KindNum:
		return NumToString(v.Num)
	case KindStr:
		var out strings.Builder
		pushBounded(&out, HostText(vm.Text(StrID(v.ID))), formatMaxLen)
		return out.String()
	case KindSym:
		return vm.Atoms.Text(Atom(v.ID))
	case KindBig:
		var out strings.Builder
		pushBounded(&out, vm.BigText(BigID(v.ID)), formatMaxLen)
		if out.Len() < formatMaxLen {
			out.WriteByte('n')
		}
		return out.String()
	case KindObj:
		var out strings.Builder
		seen := make([]ObjID, 0, 8)
		formatReadonlyInner(vm, v, &out, &seen, 0, formatMaxLen)
		return out.String()
	default:
		return "undefined"
	}
}

// pushBounded appends s to out up to maxLen bytes on a valid UTF-8 rune boundary, adding "..." if truncated.
func pushBounded(out *strings.Builder, s string, maxLen int) {
	// Skip when already at capacity, or copy whole string when it fits.
	if out.Len() >= maxLen {
		return
	}
	avail := maxLen - out.Len()
	if len(s) <= avail {
		out.WriteString(s)
		return
	}

	// Back up to a valid UTF-8 rune boundary before appending the ellipsis.
	cut := avail
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	out.WriteString(s[:cut])
	out.WriteString("...")
}

func formatReadonlyInner(vm *VM, v Value, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	if out.Len() >= maxLen {
		return
	}
	switch v.Kind {
	case KindUndef, KindUninit:
		out.WriteString("undefined")
	case KindNull:
		out.WriteString("null")
	case KindBool:
		if v.Bool {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case KindNum:
		out.WriteString(NumToString(v.Num))
	case KindStr:
		formatQuotedString(HostText(vm.Text(StrID(v.ID))), out, maxLen)
	case KindSym:
		pushBounded(out, vm.Atoms.Text(Atom(v.ID)), maxLen)
	case KindBig:
		pushBounded(out, vm.BigText(BigID(v.ID)), maxLen)
		if out.Len() < maxLen {
			out.WriteByte('n')
		}
	case KindObj:
		formatReadonlyObj(vm, ObjID(v.ID), out, seen, depth, maxLen)
	}
}

func formatQuotedString(text string, out *strings.Builder, maxLen int) {
	// Quote and escape control characters while respecting maxLen.
	out.WriteByte('"')
	for _, ch := range text {
		switch ch {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		default:
			out.WriteRune(ch)
		}
		if out.Len() >= maxLen {
			out.WriteString("...\"")
			return
		}
	}
	out.WriteByte('"')
}

func formatReadonlyObj(vm *VM, id ObjID, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Guard against excessive nesting, out-of-bounds slots, and circular references.
	if depth >= formatMaxDepth {
		out.WriteString("...")
		return
	}
	if int(id) >= len(vm.Heap.Objs) {
		out.WriteString("[Object]")
		return
	}
	for _, s := range *seen {
		if s == id {
			out.WriteString("[Circular]")
			return
		}
	}
	*seen = append(*seen, id)
	defer func() { *seen = (*seen)[:len(*seen)-1] }()

	// Dispatch formatting by heap object kind.
	obj := &vm.Heap.Objs[id]
	switch obj.Kind {
	case ObjError:
		formatErrorObj(vm, id, out, seen, depth, maxLen)
	case ObjArray:
		formatArrayObj(vm, obj, out, seen, depth, maxLen)
	case ObjClosure:
		name := ""
		if obj.Closure != nil && obj.Closure.Proto != nil {
			name = HostText(vm.Atoms.Text(obj.Closure.Proto.Name))
		}
		formatFunctionName(name, out, maxLen)
	case ObjNative:
		name := ""
		if obj.Native != nil {
			name = HostText(vm.Atoms.Text(obj.Native.Name))
		}
		formatFunctionName(name, out, maxLen)
	case ObjBound:
		out.WriteString("[Function (bound)]")
	case ObjPromise:
		out.WriteString("[Promise]")
	case ObjBytes:
		if obj.Bytes != nil {
			out.WriteString(obj.Bytes.Elem.Name())
			out.WriteByte('(')
			out.WriteString(strconv.Itoa(obj.Bytes.Len))
			out.WriteByte(')')
		} else {
			out.WriteString("[Object]")
		}
	case ObjDate:
		if math.IsNaN(obj.DateMs) {
			out.WriteString("Invalid Date")
		} else {
			out.WriteString("Date(")
			out.WriteString(NumToString(obj.DateMs))
			out.WriteByte(')')
		}
	case ObjRegExp:
		if obj.RegExp != nil {
			out.WriteByte('/')
			pushBounded(out, HostText(obj.RegExp.Source), maxLen)
			if out.Len() < maxLen {
				out.WriteByte('/')
				pushBounded(out, HostText(obj.RegExp.Flags), maxLen)
			}
		}
	case ObjMap:
		out.WriteString("Map(")
		out.WriteString(strconv.Itoa(obj.MapLive))
		out.WriteByte(')')
	case ObjSet:
		out.WriteString("Set(")
		out.WriteString(strconv.Itoa(obj.MapLive))
		out.WriteByte(')')
	case ObjWeakMap:
		out.WriteString("WeakMap { <items unknown> }")
	case ObjWeakSet:
		out.WriteString("WeakSet { <items unknown> }")
	case ObjOrdinary, ObjHostItems, ObjArguments:
		formatOrdinaryObj(vm, obj, out, seen, depth, maxLen)
	default:
		out.WriteString("[Object]")
	}
}

func formatFunctionName(name string, out *strings.Builder, maxLen int) {
	if name == "" {
		out.WriteString("[Function (anonymous)]")
		return
	}
	out.WriteString("[Function: ")
	pushBounded(out, name, maxLen)
	out.WriteByte(']')
}

func formatErrorObj(vm *VM, id ObjID, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Read name and message without invoking getters, defaulting name to "Error".
	budget := maxLen - out.Len()
	if budget < 0 {
		budget = 0
	}
	name, ok := peekStrProp(vm, id, vm.Names.Name, seen, depth+1, budget)
	if !ok {
		name = "Error"
	}
	msgBudget := budget - len(name)
	if msgBudget < 0 {
		msgBudget = 0
	}
	msg, _ := peekStrProp(vm, id, vm.Names.Message, seen, depth+1, msgBudget)

	// Format as "name: message" (or whichever component is non-empty).
	if msg == "" {
		pushBounded(out, name, maxLen)
	} else if name == "" {
		pushBounded(out, msg, maxLen)
	} else {
		pushBounded(out, name, maxLen)
		if out.Len() < maxLen {
			out.WriteString(": ")
			pushBounded(out, msg, maxLen)
		}
	}
}

func formatArrayObj(vm *VM, obj *Obj, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Format array elements separated by ", ", indicating holes and sparse tails.
	out.WriteByte('[')
	for i, item := range obj.Items {
		if i > 0 {
			out.WriteString(", ")
		}
		if out.Len() >= maxLen {
			out.WriteString("...")
			break
		}
		if item.Kind != KindUninit {
			formatReadonlyInner(vm, item, out, seen, depth+1, maxLen)
		}
	}

	// Append trailing ellipsis for sparse arrays.
	if obj.Flags&FlagSparse != 0 {
		if len(obj.Items) > 0 {
			out.WriteString(", ")
		}
		out.WriteString("...")
	}
	out.WriteByte(']')
}

func formatOrdinaryObj(vm *VM, obj *Obj, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Format own enumerable string properties, showing [Getter] for accessors.
	out.WriteByte('{')
	first := true
	for _, p := range obj.Props {
		if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
			continue
		}
		if out.Len() >= maxLen {
			out.WriteString(", ...")
			break
		}
		if first {
			out.WriteByte(' ')
			first = false
		} else {
			out.WriteString(", ")
		}
		pushBounded(out, HostText(vm.Atoms.Text(p.Key)), maxLen)
		if out.Len() >= maxLen {
			break
		}
		out.WriteString(": ")
		if p.Flags&PropAccessor != 0 {
			out.WriteString("[Getter]")
		} else {
			formatReadonlyInner(vm, p.Val, out, seen, depth+1, maxLen)
		}
	}

	// Close the object literal with a trailing space if any properties were emitted.
	if !first {
		out.WriteByte(' ')
	}
	out.WriteByte('}')
}

// peekStrProp walks id's prototype chain up to maxProtoHops without invoking getters.
func peekStrProp(vm *VM, id ObjID, key Atom, seen *[]ObjID, depth int, maxLen int) (string, bool) {
	cur := &id
	for hops := 0; cur != nil && hops < maxProtoHops; hops++ {
		if int(*cur) >= len(vm.Heap.Objs) {
			return "", false
		}
		obj := &vm.Heap.Objs[*cur]
		if p := obj.PropFind(key); p != nil {
			if p.Flags&PropAccessor != 0 {
				return "", false
			}
			switch p.Val.Kind {
			case KindStr:
				var buf strings.Builder
				pushBounded(&buf, HostText(vm.Text(StrID(p.Val.ID))), maxLen)
				return buf.String(), true
			case KindUndef, KindUninit:
				return "", false
			default:
				var buf strings.Builder
				formatReadonlyInner(vm, p.Val, &buf, seen, depth, maxLen)
				return buf.String(), true
			}
		}
		cur = obj.Proto
	}
	return "", false
}
