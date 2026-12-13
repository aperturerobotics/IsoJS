package run

import (
	"fmt"
	"strings"
)

// ---------------------------------------------------------------------------
// Dispatch bookkeeping shared with native frames
// ---------------------------------------------------------------------------

// Handler is a throw handler: where a frame continues (PC) and the stack depth, relative to the frame's
// base, it unwinds to (SP) when a call it made throws.
type Handler struct {
	PC uint32
	SP uint32
}

// NativeFrame records a native frame on the stack: the step it runs (Op and family member Sub) and where its
// slots start (Base); the callee and receiver sit in the two slots below Base.
type NativeFrame struct {
	Op   NativeOp
	Sub  uint16
	Base int
}

// GotKind discriminates the variants of Got.
type GotKind uint8

const (
	// GotValue means the property was read without calling the program.
	GotValue GotKind = iota
	// GotCall means a program getter must run: its call is pushed and Step asks the loop to make it.
	GotCall
)

// Got is the result of a stepping property read (GetStepping): a value, or a getter call to make.
type Got struct {
	Kind  GotKind
	Value Value
	Step  Step
}

// IterResult is what resuming a generator from native code gave: its value and whether it finished.
type IterResult struct {
	Value Value
	Done  bool
}

// Generator resume modes for NativeResume.
const (
	// ResumeNext resumes as next(value).
	ResumeNext = 0
	// ResumeReturn resumes as return(value), finishing the generator.
	ResumeReturn = 1
	// ResumeThrow resumes as throw(value), finishing the generator with the throw.
	ResumeThrow = 2
)

// ---------------------------------------------------------------------------
// Host settlements
// ---------------------------------------------------------------------------

// SettlementKind discriminates how a host call settled its promise.
type SettlementKind uint8

const (
	// SettleFulfilled fulfills the promise with the value.
	SettleFulfilled SettlementKind = iota
	// SettleRejected rejects the promise with the value.
	SettleRejected
	// SettleInterrupted means the host work was interrupted before it settled.
	SettleInterrupted
)

// Settlement is how a host call's promise settles.
type Settlement struct {
	Kind  SettlementKind
	Value Value
}

// InboxItem is a completed host call waiting to settle its promise.
type InboxItem struct {
	Promise    ID
	Settlement Settlement
}

// FatalError ends a run outright, whatever handlers the program has (a limit, an internal failure).
type FatalError struct {
	Kind    DiagnosticKind
	Message string
}

// Thrown is where the run last saw a value thrown.
type Thrown = ThrowSite

// ---------------------------------------------------------------------------
// Well-known names and the realm
// ---------------------------------------------------------------------------

// Names holds the atoms of property keys the VM reads by name.
type Names struct {
	Name        Atom
	Message     Atom
	Stack       Atom
	Prototype   Atom
	Constructor Atom
	Length      Atom
	Next        Atom
	Return      Atom
	Done        Atom
	Value       Atom
}

// newNames interns the well-known keys into atoms.
func newNames(atoms *Strings) Names {
	return Names{
		Name:        atoms.InternStatic("name"),
		Message:     atoms.InternStatic("message"),
		Stack:       atoms.InternStatic("stack"),
		Prototype:   atoms.InternStatic("prototype"),
		Constructor: atoms.InternStatic("constructor"),
		Length:      atoms.InternStatic("length"),
		Next:        atoms.InternStatic("next"),
		Return:      atoms.InternStatic("return"),
		Done:        atoms.InternStatic("done"),
		Value:       atoms.InternStatic("value"),
	}
}

// Realm holds the intrinsic objects every run starts with.
type Realm struct {
	ObjectProto         ID
	FunctionProto       ID
	ArrayProto          ID
	PromiseProto        ID
	ErrorProto          ID
	TypeErrorProto      ID
	RangeErrorProto     ID
	ReferenceErrorProto ID
	SyntaxErrorProto    ID
	// ErrorCtors maps each Error constructor to the prototype its instances get.
	ErrorCtors map[ID]ID
}

// ---------------------------------------------------------------------------
// The VM
// ---------------------------------------------------------------------------

// CallHookFunc replaces how the VM calls a function (an interpreter or a test installs one).
type CallHookFunc func(vm *VM, callee Value, this Value, args []Value) (Value, error)

// EnterClosureHookFunc pushes the frame of closure ctor whose callee slot is at fpos with argc arguments.
type EnterClosureHookFunc func(vm *VM, ctor ID, fpos int, argc int) error

// CallOpHookFunc executes a call instruction over [fn, this, args...] on top of the stack; it reports
// whether it pushed a frame.
type CallOpHookFunc func(vm *VM, argc int) (bool, error)

// VM is one run's machine state: its heap, stack, frames, tables, and what the run reports.
type VM struct {
	// Heap holds every object, indexed by ID.
	Heap []*Obj
	// Stack holds the slots of every frame.
	Stack []Slot
	// Handlers are the throw handlers native frames pushed.
	Handlers []Handler
	// NativeFrames are the native frames on the stack, innermost last.
	NativeFrames []NativeFrame

	// Atoms interns property keys; strs/strIndex intern string values.
	Atoms    *Strings
	strs     []string
	strIndex map[string]StrID

	Names  Names
	Realm  Realm
	Host   *RunHost
	Limits Limits

	// Protos are the function bodies loaded; Entry is the index of the program's entry body.
	Protos []*FuncProto
	Entry  int
	// GlobalMap holds the run's global bindings.
	GlobalMap map[Atom]Value

	// Fatal ends the run whatever handlers the program has.
	Fatal *FatalError
	// OutcomeVal and OutcomeErr are the run's completion value or uncaught throw.
	OutcomeVal *Value
	OutcomeErr *Value
	// ResultData is a result already converted to data, which wins over OutcomeVal's conversion.
	ResultData *Data
	// ThrownVal and ThrownInfo are the value the run last threw and where.
	ThrownVal  *Value
	ThrownInfo *Thrown

	// Inbox holds completed host calls waiting to settle their promises.
	Inbox []InboxItem
	// Logs are the console lines kept; logsDropped counts lines dropped past the output limit.
	Logs        []string
	logsDropped int
	logBytes    int

	// Constructing is set while a constructor frame is entered; NewTarget is new.target for a native construct.
	Constructing bool
	NewTarget    *ID
	// OpAccess makes a property read hand a program getter back in GetterHit instead of calling it.
	OpAccess  bool
	GetterHit *Value
	// ResumableRun is set while the program runs in a run that can suspend.
	ResumableRun bool
	// BytecodeCount counts built-ins finished as bytecode finishes them (see BytecodeBuiltin).
	BytecodeCount uint64

	SnapshotBase  SnapshotBase
	LineOffset    uint32
	Code          string
	ProgramRange  *[2]uint32
	Locale        string
	ModuleSources []*ModuleSource

	// CallHook, EnterClosureHook, and CallOpHook let an interpreter (or a test) run program code.
	CallHook         CallHookFunc
	EnterClosureHook EnterClosureHookFunc
	CallOpHook       CallOpHookFunc
}

// NewVM returns a VM for host with limits, interning keys into atoms. A nil host or atom table gets a fresh one.
func NewVM(host *RunHost, limits Limits, atoms *Strings) *VM {
	if atoms == nil {
		atoms = FreshStrings()
	}
	if host == nil {
		host = NewRunHost(nil, nil, false, NewRun("", NullData()))
	}
	vm := &VM{
		Atoms:     atoms,
		strIndex:  map[string]StrID{},
		Names:     newNames(atoms),
		Host:      host,
		Limits:    limits,
		GlobalMap: map[Atom]Value{},
	}
	vm.setupRealm()
	return vm
}

// errorKinds lists the Error constructors of the realm, base Error first.
var errorKinds = []string{"Error", "TypeError", "RangeError", "ReferenceError", "SyntaxError"}

// setupRealm allocates the intrinsic prototypes and the Error constructors.
func (vm *VM) setupRealm() {
	objProto := vm.Alloc(NewObj(nil, KindOrdinary))
	fnProto := vm.Alloc(&Obj{Proto: &objProto, Kind: KindNative, Native: &NativeData{}})
	vm.Realm = Realm{
		ObjectProto:   objProto,
		FunctionProto: fnProto,
		ArrayProto:    vm.Alloc(NewObj(&objProto, KindOrdinary)),
		PromiseProto:  vm.Alloc(NewObj(&objProto, KindOrdinary)),
		ErrorCtors:    map[ID]ID{},
	}

	// Each Error kind gets a prototype (inheriting Error.prototype) and a native constructor.
	var baseProto, baseCtor ID
	for i, name := range errorKinds {
		protoOfProto, protoOfCtor := objProto, fnProto
		if i > 0 {
			protoOfProto, protoOfCtor = baseProto, baseCtor
		}
		proto := vm.Alloc(NewObj(&protoOfProto, KindOrdinary))
		vm.DefineFlags(proto, vm.Names.Name, vm.StrVal(name), PropHidden)
		vm.DefineFlags(proto, vm.Names.Message, vm.StrVal(""), PropHidden)
		ctor := vm.Alloc(&Obj{
			Proto:  &protoOfCtor,
			Kind:   KindNative,
			Native: &NativeData{Name: name, Ctor: true, Fn: errorConstructor(proto)},
		})
		vm.DefineFlags(ctor, vm.Names.Name, vm.StrVal(name), PropHidden|PropReadOnly)
		vm.DefineFlags(ctor, vm.Names.Prototype, ObjValue(proto), PropFixed)
		vm.DefineFlags(proto, vm.Names.Constructor, ObjValue(ctor), PropHidden)
		vm.Realm.ErrorCtors[ctor] = proto
		switch name {
		case "Error":
			baseProto, baseCtor = proto, ctor
			vm.Realm.ErrorProto = proto
		case "TypeError":
			vm.Realm.TypeErrorProto = proto
		case "RangeError":
			vm.Realm.RangeErrorProto = proto
		case "ReferenceError":
			vm.Realm.ReferenceErrorProto = proto
		case "SyntaxError":
			vm.Realm.SyntaxErrorProto = proto
		}
	}
}

// errorConstructor returns the native behind an Error constructor whose instances default to proto.
func errorConstructor(proto ID) NativeFunc {
	return func(vm *VM, call NativeArgs) (Value, error) {
		// A subclass's new.target supplies the instance's prototype.
		instProto := proto
		if call.NewTarget != nil {
			if p, ok := vm.GetObj(*call.NewTarget, vm.Names.Prototype).AsObj(); ok {
				instProto = p
			}
		}
		id := vm.newError(instProto)
		if len(call.Args) > 0 && call.Args[0].Kind != ValUndef {
			vm.DefineFlags(id, vm.Names.Message, vm.StrVal(vm.QuietString(call.Args[0])), PropHidden)
		}
		return ObjValue(id), nil
	}
}

// ---------------------------------------------------------------------------
// Running
// ---------------------------------------------------------------------------

// Running is a started run: its VM, its source, and the entry body to call.
type Running struct {
	VM         *VM
	Code       string
	Entry      int
	TypeScript bool
	runHook    RunHook
}

// NewRunning returns a run of vm's loaded program (its entry is the one Load recorded).
func NewRunning(vm *VM, code string, typescript bool) *Running {
	return NewRunningWithEntry(vm, code, vm.Entry, typescript)
}

// NewRunningWithEntry returns a run of vm that calls the body at index entry.
func NewRunningWithEntry(vm *VM, code string, entry int, typescript bool) *Running {
	return &Running{VM: vm, Code: code, Entry: entry, TypeScript: typescript}
}

// Run drives the run to its end: through the runtime's RunHook when it has one, otherwise by calling the
// program's entry and copying out its outcome.
func (r *Running) Run() (Outcome, error) {
	if r.runHook != nil {
		return r.runHook(r)
	}
	CallMain(r.VM, r.Entry)
	return Finish(r), nil
}

// ---------------------------------------------------------------------------
// Heap, stack, and strings
// ---------------------------------------------------------------------------

// Alloc adds o to the heap and returns its id.
func (vm *VM) Alloc(o *Obj) ID {
	vm.Heap = append(vm.Heap, o)
	return ID(len(vm.Heap) - 1)
}

// markContained records that val is now held by another object's property.
func (vm *VM) markContained(val Value) {
	if id, ok := val.AsObj(); ok && int(id) < len(vm.Heap) {
		vm.Heap[id].Contained = true
	}
}

// Push pushes v onto the stack.
func (vm *VM) Push(v Value) { vm.Stack = append(vm.Stack, PackSlot(v)) }

// Pop pops the top of the stack.
func (vm *VM) Pop() Value {
	n := len(vm.Stack) - 1
	v := vm.Stack[n].Get()
	vm.Stack = vm.Stack[:n]
	return v
}

// Top returns the top of the stack without popping it.
func (vm *VM) Top() Value { return vm.Stack[len(vm.Stack)-1].Get() }

// StrVal interns s as a string value.
func (vm *VM) StrVal(s string) Value {
	id, ok := vm.strIndex[s]
	if !ok {
		id = StrID(len(vm.strs))
		vm.strs = append(vm.strs, s)
		vm.strIndex[s] = id
	}
	return Value{Kind: ValStr, Str: id}
}

// Text returns the text of a string value's id.
func (vm *VM) Text(id StrID) string {
	if int(id) >= len(vm.strs) {
		return ""
	}
	return vm.strs[id]
}

// KeyText returns a property key's text; a well-known symbol reads as its description.
func (vm *VM) KeyText(key Atom) string { return vm.Atoms.Text(key) }

// KeyOf converts a value to a property key. Objects convert by their quiet string form, without calling
// the program.
func (vm *VM) KeyOf(v Value) (Atom, error) {
	switch v.Kind {
	case ValSym:
		return v.Sym, nil
	case ValStr:
		return vm.Atoms.Intern(vm.Text(v.Str)), nil
	default:
		return vm.Atoms.Intern(vm.QuietString(v)), nil
	}
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// newError allocates an Error object with proto whose stack header is formatted when first read.
func (vm *VM) newError(proto ID) ID {
	id := vm.Alloc(NewObj(&proto, KindError))
	vm.DefineFlags(id, vm.Names.Stack, vm.StrVal(""), PropHidden|PropPendingStack)
	return id
}

// errorWith allocates an Error object with proto and message.
func (vm *VM) errorWith(proto ID, msg string) Value {
	id := vm.newError(proto)
	vm.DefineFlags(id, vm.Names.Message, vm.StrVal(msg), PropHidden)
	return ObjValue(id)
}

// TypeError returns a new TypeError with msg.
func (vm *VM) TypeError(msg string) Value { return vm.errorWith(vm.Realm.TypeErrorProto, msg) }

// RangeError returns a new RangeError with msg.
func (vm *VM) RangeError(msg string) Value { return vm.errorWith(vm.Realm.RangeErrorProto, msg) }

// ReferenceError returns a new ReferenceError with msg.
func (vm *VM) ReferenceError(msg string) Value {
	return vm.errorWith(vm.Realm.ReferenceErrorProto, msg)
}

// SyntaxError returns a new SyntaxError with msg.
func (vm *VM) SyntaxError(msg string) Value { return vm.errorWith(vm.Realm.SyntaxErrorProto, msg) }

// IsErrorCtor reports whether id is one of the realm's Error constructors.
func (vm *VM) IsErrorCtor(id ID) bool {
	_, ok := vm.Realm.ErrorCtors[id]
	return ok
}

// ErrorParts returns an error's name and message as its prototype chain holds them, without calling getters.
func (vm *VM) ErrorParts(id ID) (string, string) {
	name := "Error"
	if v := vm.lookupData(id, vm.Names.Name); v.Kind != ValUndef {
		name = vm.QuietString(v)
	}
	msg := ""
	if v := vm.lookupData(id, vm.Names.Message); v.Kind != ValUndef {
		msg = vm.QuietString(v)
	}
	return name, msg
}

// ErrorToString formats an error as Error.prototype.toString does: "name: message".
func (vm *VM) ErrorToString(id ID) string {
	name, msg := vm.ErrorParts(id)
	switch {
	case msg == "":
		return name
	case name == "":
		return msg
	default:
		return name + ": " + msg
	}
}

// FixStack formats a pending error stack: its header ("name: message") is prepended to the trace it kept,
// and the property becomes an ordinary one. It returns the stack's value.
func (vm *VM) FixStack(id ID, key Atom) Value {
	p := vm.Heap[id].Props.Prop(key)
	if p == nil {
		return UndefValue()
	}
	if p.Flags&PropPendingStack != 0 {
		trace := ""
		if p.Val.Kind == ValStr {
			trace = vm.Text(p.Val.Str)
		}
		header := vm.ErrorToString(id)
		// The header may grow the heap's string table, so re-find the property afterwards.
		val := vm.StrVal(header + trace)
		p = vm.Heap[id].Props.Prop(key)
		p.Val = val
		p.Flags &^= PropPendingStack
	}
	return p.Val
}

// AccessorError is the TypeError for a built-in accessor read on a receiver that does not have it.
func (vm *VM) AccessorError(_ ID, key Atom) Value {
	return vm.TypeError(fmt.Sprintf("Method get %s called on incompatible receiver", vm.KeyShown(key)))
}

// ---------------------------------------------------------------------------
// Source positions and logs
// ---------------------------------------------------------------------------

// LineColWithOffset returns the 1-based line and UTF-16 column of byte offset in code, with lineOffset
// wrapper lines removed from the line (never below line 1).
func LineColWithOffset(code string, offset uint32, lineOffset uint32) Location {
	end := int(offset)
	if end > len(code) {
		end = len(code)
	}
	before := code[:end]
	line := uint32(strings.Count(before, "\n")) + 1
	lineStart := strings.LastIndexByte(before, '\n') + 1
	col := uint32(utf16Len(before[lineStart:])) + 1
	if line > lineOffset {
		line -= lineOffset
	} else {
		line = 1
	}
	if line < 1 {
		line = 1
	}
	return Location{Line: line, Column: col}
}

// SourceInfo returns the file name, code, and line offset of a module source tag.
func (vm *VM) SourceInfo(source uint32) (string, string, uint32) {
	i := int(source) - 1
	if i < 0 || i >= len(vm.ModuleSources) || vm.ModuleSources[i] == nil {
		return "<program>", vm.Code, vm.LineOffset
	}
	m := vm.ModuleSources[i]
	return m.Name, m.Code, m.LineOffset
}

// Log keeps a console line, dropping it once the kept lines pass the output limit.
func (vm *VM) Log(line string) {
	if max := vm.Limits.MaxOutputBytes; max != nil && vm.logBytes+len(line)+1 > *max {
		vm.logsDropped++
		return
	}
	vm.logBytes += len(line) + 1
	vm.Logs = append(vm.Logs, line)
}

// TakeLogs returns the kept console lines and how many were dropped, clearing both.
func (vm *VM) TakeLogs() ([]string, int) {
	logs, dropped := vm.Logs, vm.logsDropped
	vm.Logs, vm.logsDropped, vm.logBytes = nil, 0, 0
	return logs, dropped
}
