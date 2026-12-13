package vmrt

import (
	"math"
	"math/big"
	stdstrings "strings"

	pstr "github.com/aperturerobotics/isojs/strings"
)

// MaxCallDepth bounds nested VM calls before StackSpent reports exhaustion.
const MaxCallDepth = 512

// ThrewPC is the sentinel handler PC that routes a thrown value back into the
// owning native frame as an InputThrew transition instead of a bytecode jump.
const ThrewPC uint32 = math.MaxUint32

// Generator resume requests, shared by delegated generators and
// async-from-sync iterator adaptation.
const (
	ReqNext   = 0
	ReqReturn = 1
	ReqThrow  = 2
)

// Promise settlement states stored in Obj.PromiseSt.
const (
	PromisePending   PromiseState = 0
	PromiseFulfilled PromiseState = 1
	PromiseRejected  PromiseState = 2
)

// ---------------------------------------------------------------------------
// Atoms and strings
// ---------------------------------------------------------------------------

// AtomTable is the per-VM string arena and property-key interner. String IDs
// are exposed as raw uint32 Value payloads so they can be read straight from
// Value.ID.
type AtomTable struct {
	strs *pstr.Strings
}

// NewAtomTable creates an interner whose first atoms are the well-known
// symbols, matching the pstr.Sym* constants.
func NewAtomTable() *AtomTable {
	t := &AtomTable{strs: pstr.New()}
	for _, a := range []pstr.Atom{pstr.SymIterator, pstr.SymAsyncIterator, pstr.SymToPrimitive, pstr.SymToStringTag} {
		t.strs.Intern(SymbolText(a))
	}
	return t
}

// Intern returns the atom for s, inserting it if needed.
func (t *AtomTable) Intern(s string) pstr.Atom { return t.strs.Intern(s) }

// InternStatic interns a compile-time constant key. It is equivalent to
// Intern; the separate name documents call sites using literal keys.
func (t *AtomTable) InternStatic(s string) pstr.Atom { return t.strs.Intern(s) }

// Text returns the canonical text of atom a.
func (t *AtomTable) Text(a pstr.Atom) string { return t.strs.Text(a) }

// AtomStr returns the string ID (a ValStr payload) backing atom a.
func (t *AtomTable) AtomStr(a pstr.Atom) uint32 { return uint32(t.strs.AtomStr(a)) }

// Alloc stores s as a fresh, non-interned string and returns its ID.
func (t *AtomTable) Alloc(s string) uint32 { return uint32(t.strs.Alloc(s)) }

// Get returns the run text of string id.
func (t *AtomTable) Get(id uint32) string { return t.strs.Get(pstr.StrID(id)) }

// IsWTF reports whether string id is carrier text holding unpaired surrogates
// (or escaped U+10FFFF), and therefore needs UTF-16 aware handling.
func (t *AtomTable) IsWTF(id uint32) bool { return pstr.HasMark(t.Get(id)) }

// IsSymbol reports whether a is a well-known symbol rather than a string key.
func IsSymbol(a pstr.Atom) bool { return a <= pstr.SymToStringTag }

// Names caches atoms for property keys the runtime reads frequently.
type Names struct {
	Name    pstr.Atom
	Message pstr.Atom
	ToJSON  pstr.Atom
	Done    pstr.Atom
	Value   pstr.Atom
	Next    pstr.Atom
	Return  pstr.Atom
	Throw   pstr.Atom
}

func newNames(t *AtomTable) Names {
	return Names{
		Name:    t.Intern("name"),
		Message: t.Intern("message"),
		ToJSON:  t.Intern("toJSON"),
		Done:    t.Intern("done"),
		Value:   t.Intern("value"),
		Next:    t.Intern("next"),
		Return:  t.Intern("return"),
		Throw:   t.Intern("throw"),
	}
}

// ---------------------------------------------------------------------------
// Native frames and stepping
// ---------------------------------------------------------------------------

// NativeOp identifies the subsystem that owns a native frame.
type NativeOp uint8

const (
	// NativeOpNone marks a plain frame that only reserves stack slots.
	NativeOpNone NativeOp = iota
	// NativeOpIteration marks a frame driven by the iteration state machine.
	NativeOpIteration
)

// Handler is a catch target registered by a native frame. SP is relative to
// the frame base.
type Handler struct {
	PC uint32
	SP uint32
}

// NativeFrame is one activation of a native state machine. Its slots live on
// vm.Stack starting at Base.
type NativeFrame struct {
	Op       NativeOp
	Sub      uint16
	Base     int
	Callee   Slot
	This     Slot
	Handlers []Handler
}

// Frame is a handle to vm.Frames[Idx]. It stays valid while frames are pushed
// above it, because it holds an index rather than a pointer.
type Frame struct {
	Idx int
}

func (f Frame) native(vm *VM) *NativeFrame { return &vm.Frames[f.Idx] }

// Base returns the stack index of the frame's first slot.
func (f Frame) Base(vm *VM) int { return f.native(vm).Base }

// Slot returns slot i of the frame.
func (f Frame) Slot(vm *VM, i int) Slot { return vm.Stack[f.Base(vm)+i] }

// Get returns the value in slot i of the frame.
func (f Frame) Get(vm *VM, i int) Value { return f.Slot(vm, i).Get() }

// Set stores v in slot i of the frame.
func (f Frame) Set(vm *VM, i int, v Value) { vm.Stack[f.Base(vm)+i] = PackSlot(v) }

// Index reads slot i as a small integer (0 if it is not a number).
func (f Frame) Index(vm *VM, i int) int {
	if n, ok := f.Get(vm, i).AsNum(); ok {
		return int(n)
	}
	return 0
}

// SetIndex stores the small integer n in slot i.
func (f Frame) SetIndex(vm *VM, i int, n int) { f.Set(vm, i, NumVal(float64(n))) }

// Callee returns the function the frame was entered with.
func (f Frame) Callee(vm *VM) Slot { return f.native(vm).Callee }

// This returns the receiver the frame was entered with.
func (f Frame) This(vm *VM) Slot { return f.native(vm).This }

// CallSlotsAs builds a Step asking the driver to call callee with receiver
// this and args, then resume the frame with the outcome.
func (f Frame) CallSlotsAs(callee, this Slot, args []Slot, kind StepKind) Step {
	return Step{Kind: kind, Callee: callee, This: this, Args: args}
}

// StepKind discriminates native frame transitions.
type StepKind uint8

const (
	// StepDone finishes the frame, producing Value.
	StepDone StepKind = iota
	// StepDoneEmpty finishes the frame without producing a value.
	StepDoneEmpty
	// StepJump finishes the frame and continues the caller at Target.
	StepJump
	// StepCall calls Callee, charging it against the call budget.
	StepCall
	// StepCallUncounted calls Callee without charging the call budget.
	StepCallUncounted
	// StepPushed means a child native frame was pushed and must run first.
	StepPushed
)

// Step is the outcome of one native frame transition.
type Step struct {
	Kind   StepKind
	Value  Value
	Target int
	Callee Slot
	This   Slot
	Args   []Slot
}

// InputKind discriminates what a native frame is resumed with.
type InputKind uint8

const (
	// InputStart is the first transition of a freshly entered frame.
	InputStart InputKind = iota
	// InputReturned delivers the result of a requested call or child frame.
	InputReturned
	// InputThrew delivers the error thrown by a requested call or child frame.
	InputThrew
)

// Input resumes a native frame.
type Input struct {
	Kind  InputKind
	Slot  Slot
	Error Value
}

// GotKind discriminates the outcome of GetStepping.
type GotKind uint8

const (
	// GotValue means the property was read synchronously into Value.
	GotValue GotKind = iota
	// GotCall means a program getter must run; Step requests that call.
	GotCall
)

// Got is the result of a stepping property read.
type Got struct {
	Kind  GotKind
	Value Value
	Step  Step
}

// ---------------------------------------------------------------------------
// VM
// ---------------------------------------------------------------------------

// Limits holds configurable per-run resource limits.
type Limits struct {
	// MaxValueDepth overrides the default nesting bound for host-boundary
	// conversions when non-nil.
	MaxValueDepth *int
}

// Entry is an own enumerable data property.
type Entry struct {
	Key   pstr.Atom
	Value Value
}

// ShownEntry is an own enumerable property as shown by console formatting.
// Accessor properties carry a Label such as "[Getter]" instead of a value.
type ShownEntry struct {
	Key        pstr.Atom
	Value      Value
	IsAccessor bool
	Label      string
}

// VM holds the heap, strings, stack, and native frames of one run.
type VM struct {
	Heap   []Obj
	Atoms  *AtomTable
	Names  Names
	Limits Limits

	Stack  []Slot
	Frames []NativeFrame
	// Entered is set when a native frame is pushed; drivers clear it once
	// they have taken over the new frame.
	Entered bool

	// FuelAmt is the remaining execution fuel, decremented by Fuel.
	FuelAmt int32

	// MarkFunctions makes ToData emit a function marker instead of omitting
	// callables.
	MarkFunctions bool
	// BigIntHasToJSON records that BigInt.prototype.toJSON was installed, so
	// JSON.stringify must take the general walk for BigInts.
	BigIntHasToJSON bool
	// DateProtoID and URLProtoID identify built-in prototypes whose toJSON is
	// native; 0 means absent.
	DateProtoID ID
	URLProtoID  ID

	bigs      []*big.Int
	jsonStamp uint32
	depth     int
}

// NewVM creates an empty VM. Heap slot 0 is reserved so that ID 0 can mean
// "no object" in fields such as DateProtoID.
func NewVM() *VM {
	atoms := NewAtomTable()
	return &VM{
		Heap:  []Obj{{Kind: KindOrdinary}},
		Atoms: atoms,
		Names: newNames(atoms),
	}
}

// Alloc appends obj to the heap and returns its ID.
func (vm *VM) Alloc(obj Obj) ID {
	vm.Heap = append(vm.Heap, obj)
	return ID(len(vm.Heap) - 1)
}

// NewObject allocates an empty ordinary object.
func (vm *VM) NewObject() ID { return vm.Alloc(Obj{Kind: KindOrdinary}) }

// NewArray allocates an array holding items.
func (vm *VM) NewArray(items []Value) Value {
	return ObjVal(vm.Alloc(Obj{Kind: KindArray, Items: items}))
}

// NewNative allocates a native function object. A nil fn returns undefined.
func (vm *VM) NewNative(fn NativeFn) Value {
	return ObjVal(vm.Alloc(Obj{Kind: KindNative, Fn: fn}))
}

// NewError allocates an Error object with own name and message properties.
func (vm *VM) NewError(name, message string) Value {
	// Store name and message as own data properties so Peek can read them.
	id := vm.Alloc(Obj{Kind: KindError})
	vm.Define(id, vm.Names.Name, vm.StringVal(name))
	vm.Define(id, vm.Names.Message, vm.StringVal(message))
	return ObjVal(id)
}

// TypeError creates a TypeError value.
func (vm *VM) TypeError(msg string) Value { return vm.NewError("TypeError", msg) }

// RangeError creates a RangeError value.
func (vm *VM) RangeError(msg string) Value { return vm.NewError("RangeError", msg) }

// SyntaxError creates a SyntaxError value.
func (vm *VM) SyntaxError(msg string) Value { return vm.NewError("SyntaxError", msg) }

// BigIntJSONError creates the TypeError JSON.stringify throws for BigInts.
func (vm *VM) BigIntJSONError() Value {
	return vm.TypeError("Do not know how to serialize a BigInt")
}

// NewBigInt allocates a BigInt from its decimal text (0 if malformed).
func (vm *VM) NewBigInt(text string) Value {
	// Parse base-10 text, falling back to zero, and append it to the BigInt table.
	n, ok := new(big.Int).SetString(text, 10)
	if !ok {
		n = new(big.Int)
	}
	vm.bigs = append(vm.bigs, n)
	return BigVal(ID(len(vm.bigs) - 1))
}

// BigText returns the decimal text of BigInt id, without the "n" suffix.
func (vm *VM) BigText(id ID) string {
	if int(id) >= len(vm.bigs) {
		return "0"
	}
	return vm.bigs[id].String()
}

// Text returns the run text of string id (a ValStr payload).
func (vm *VM) Text(id uint32) string { return vm.Atoms.Get(id) }

// StringVal allocates a fresh string value holding run text s.
func (vm *VM) StringVal(s string) Value { return StrVal(pstr.StrID(vm.Atoms.Alloc(s))) }

// StringOfStr wraps already-decoded run text s as a string value.
func (vm *VM) StringOfStr(s string) Value { return vm.StringVal(s) }

// StaticStr returns an interned string value for a constant s.
func (vm *VM) StaticStr(s string) Value { return vm.AtomVal(vm.Atoms.InternStatic(s)) }

// AtomVal returns the property key a as a value: a symbol for well-known
// symbol atoms, otherwise the interned string.
func (vm *VM) AtomVal(a pstr.Atom) Value {
	if IsSymbol(a) {
		return SymVal(a)
	}
	return StrVal(pstr.StrID(vm.Atoms.AtomStr(a)))
}

// ---------------------------------------------------------------------------
// Properties
// ---------------------------------------------------------------------------

// maxProtoHops bounds prototype chain walks so cyclic chains cannot hang.
const maxProtoHops = 1 << 12

func (o *Obj) ownProp(key pstr.Atom) *Property {
	for i := range o.Props {
		if o.Props[i].Key == key {
			return &o.Props[i]
		}
	}
	return nil
}

// lookup finds key on id or its prototype chain.
func (vm *VM) lookup(id ID, key pstr.Atom) *Property {
	for hops := 0; int(id) < len(vm.Heap) && hops < maxProtoHops; hops++ {
		o := &vm.Heap[id]
		if p := o.ownProp(key); p != nil {
			return p
		}
		if !o.HasProto {
			break
		}
		id = o.Proto
	}
	return nil
}

func (vm *VM) setProp(id ID, p Property) {
	// Flag accessor-bearing objects, then overwrite in place or append to keep insertion order.
	o := &vm.Heap[id]
	if p.Flags&PropAccessor != 0 {
		o.Flags |= FlagAccessors
	}
	if cur := o.ownProp(p.Key); cur != nil {
		*cur = p
		return
	}
	o.Props = append(o.Props, p)
}

// Define creates or overwrites an own enumerable data property.
func (vm *VM) Define(id ID, key pstr.Atom, v Value) {
	vm.setProp(id, Property{Key: key, Value: v, Flags: PropEnumerable})
}

// DefineAccessor creates or overwrites an own enumerable accessor property.
// Pass Undef for a missing getter or setter.
func (vm *VM) DefineAccessor(id ID, key pstr.Atom, getter, setter Value) {
	vm.setProp(id, Property{Key: key, Getter: getter, Setter: setter, Flags: PropEnumerable | PropAccessor})
}

// Peek reads key from id and its prototype chain without running user code:
// accessor properties read as undefined.
func (vm *VM) Peek(id ID, key pstr.Atom) Value {
	p := vm.lookup(id, key)
	if p == nil || p.Flags&PropAccessor != 0 {
		return Undef()
	}
	return p.Value
}

// HasProgramGetter reports whether reading key from id would run a getter.
func (vm *VM) HasProgramGetter(id ID, key pstr.Atom) bool {
	p := vm.lookup(id, key)
	return p != nil && p.Flags&PropAccessor != 0 && vm.IsCallable(p.Getter)
}

// GetObj reads key from id, invoking a getter if present.
func (vm *VM) GetObj(id ID, key pstr.Atom) (Value, *Value) {
	p := vm.lookup(id, key)
	switch {
	case p == nil:
		return Undef(), nil
	case p.Flags&PropAccessor == 0:
		return p.Value, nil
	case p.Getter.IsNullish():
		return Undef(), nil
	default:
		return vm.Call(p.Getter, ObjVal(id), nil)
	}
}

// GetStepping reads key from id for a native frame. Data properties are read
// immediately; a getter is returned as a call Step so the frame's driver runs
// it and resumes the frame with the result.
func (vm *VM) GetStepping(id ID, key pstr.Atom) (Got, *Value) {
	p := vm.lookup(id, key)
	switch {
	case p == nil:
		return Got{Kind: GotValue, Value: Undef()}, nil
	case p.Flags&PropAccessor == 0:
		return Got{Kind: GotValue, Value: p.Value}, nil
	case p.Getter.IsNullish():
		return Got{Kind: GotValue, Value: Undef()}, nil
	case !vm.IsCallable(p.Getter):
		err := vm.TypeError("Getter must be a function.")
		return Got{}, &err
	default:
		step := Step{Kind: StepCallUncounted, Callee: PackSlot(p.Getter), This: PackSlot(ObjVal(id))}
		return Got{Kind: GotCall, Step: step}, nil
	}
}

// OwnEntries returns id's own enumerable string-keyed data properties in
// insertion order. Accessors and symbol keys are skipped.
func (vm *VM) OwnEntries(id ID) []Entry {
	props := vm.Heap[id].Props
	out := make([]Entry, 0, len(props))
	for _, p := range props {
		if p.Flags&PropEnumerable == 0 || p.Flags&PropAccessor != 0 || IsSymbol(p.Key) {
			continue
		}
		out = append(out, Entry{Key: p.Key, Value: p.Value})
	}
	return out
}

// ShownEntries returns id's own enumerable string-keyed properties for
// console display, labelling accessors instead of invoking them.
func (vm *VM) ShownEntries(id ID) []ShownEntry {
	props := vm.Heap[id].Props
	out := make([]ShownEntry, 0, len(props))
	for _, p := range props {
		if p.Flags&PropEnumerable == 0 || IsSymbol(p.Key) {
			continue
		}
		if p.Flags&PropAccessor == 0 {
			out = append(out, ShownEntry{Key: p.Key, Value: p.Value})
			continue
		}
		get, set := !p.Getter.IsNullish(), !p.Setter.IsNullish()
		label := "[Getter/Setter]"
		switch {
		case get && !set:
			label = "[Getter]"
		case set && !get:
			label = "[Setter]"
		}
		out = append(out, ShownEntry{Key: p.Key, Value: Undef(), IsAccessor: true, Label: label})
	}
	return out
}

// StartJSONWalk begins a JSON.stringify walk and returns its unique, nonzero
// stamp used to detect revisited objects via Obj.JSONStamp.
func (vm *VM) StartJSONWalk() uint32 {
	vm.jsonStamp++
	if vm.jsonStamp == 0 {
		vm.jsonStamp = 1
	}
	return vm.jsonStamp
}

// ---------------------------------------------------------------------------
// Calls and conversions
// ---------------------------------------------------------------------------

// IsCallable reports whether v is a callable object.
func (vm *VM) IsCallable(v Value) bool {
	id, ok := v.AsObj()
	return ok && int(id) < len(vm.Heap) && vm.Heap[id].IsCallable()
}

// Call invokes fn with receiver this and args, returning the result or the
// thrown value.
func (vm *VM) Call(fn, this Value, args []Value) (Value, *Value) {
	if !vm.IsCallable(fn) {
		err := vm.TypeError("Value is not a function.")
		return Undef(), &err
	}
	if vm.StackSpent() {
		err := vm.RangeError("Maximum call stack size exceeded")
		return Undef(), &err
	}
	native := vm.Heap[fn.ID].Fn
	if native == nil {
		return Undef(), nil
	}
	vm.depth++
	defer func() { vm.depth-- }()
	return native(vm, this, args)
}

// StackSpent reports whether call nesting has reached MaxCallDepth.
func (vm *VM) StackSpent() bool { return vm.depth >= MaxCallDepth }

// Truthy implements ECMAScript ToBoolean.
func (vm *VM) Truthy(v Value) bool {
	switch v.Tag {
	case ValBool:
		return v.B
	case ValNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case ValStr:
		return vm.Text(v.ID) != ""
	case ValBig:
		return int(v.ID) < len(vm.bigs) && vm.bigs[v.ID].Sign() != 0
	case ValSym, ValObj:
		return true
	default:
		return false
	}
}

// QuietString converts v to a string without running user code.
func (vm *VM) QuietString(v Value) string {
	switch v.Tag {
	case ValUndef, ValUninit:
		return "undefined"
	case ValNull:
		return "null"
	case ValBool:
		if v.B {
			return "true"
		}
		return "false"
	case ValNum:
		var b stdstrings.Builder
		pstr.WriteNum(&b, v.Num)
		return b.String()
	case ValStr:
		return vm.Text(v.ID)
	case ValSym:
		return SymbolText(pstr.Atom(v.ID))
	case ValBig:
		return vm.BigText(v.ID)
	default:
		return "[object Object]"
	}
}

// Fuel charges n units against the run's remaining fuel.
func (vm *VM) Fuel(n int32) { vm.FuelAmt -= n }

// ---------------------------------------------------------------------------
// Native frame stack
// ---------------------------------------------------------------------------

// EnterNativeWith pushes a native frame owned by op/sub whose slots are
// initialized from slots, and returns a handle to it.
func (vm *VM) EnterNativeWith(op NativeOp, sub uint16, callee, this Value, slots []Value) Frame {
	vm.Frames = append(vm.Frames, NativeFrame{
		Op:     op,
		Sub:    sub,
		Base:   len(vm.Stack),
		Callee: PackSlot(callee),
		This:   PackSlot(this),
	})
	for _, v := range slots {
		vm.Stack = append(vm.Stack, PackSlot(v))
	}
	vm.Entered = true
	return Frame{Idx: len(vm.Frames) - 1}
}

// PopFrame discards the top native frame and its stack slots.
func (vm *VM) PopFrame() {
	if len(vm.Frames) == 0 {
		return
	}
	top := vm.Frames[len(vm.Frames)-1]
	vm.Stack = vm.Stack[:top.Base]
	vm.Frames = vm.Frames[:len(vm.Frames)-1]
}

// PushHandler registers a catch handler on the top native frame.
func (vm *VM) PushHandler(h Handler) {
	if len(vm.Frames) == 0 {
		return
	}
	top := &vm.Frames[len(vm.Frames)-1]
	top.Handlers = append(top.Handlers, h)
}
