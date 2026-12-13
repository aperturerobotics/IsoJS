// Package vmcore is the core of the IsoJS virtual machine: the object
// heap, the string and atom table, property access, calls into functions,
// native stepping frames, and the job queue. It builds directly on the
// isojs/value and isojs/object packages.
package vmcore

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Re-exported value and object types, so users of this package can name them
// without importing the lower layers.
type (
	// Value is a program value.
	Value = value.Value
	// Id is the index of an object in the heap.
	Id = value.Id
	// StrId is the index of a string in the string table.
	StrId = value.StrId
	// Slot is a NaN-boxed Value.
	Slot = value.Slot
	// Obj is a heap object.
	Obj = object.Obj
	// Atom is an interned property key.
	Atom = object.Atom
	// Props is an object's insertion-ordered property storage.
	Props = object.Props
	// Accessor is an accessor property's getter and setter.
	Accessor = object.Accessor
	// PromiseData is a promise's state and reactions.
	PromiseData = object.PromiseData
	// AsyncGen is an async generator's state.
	AsyncGen = object.AsyncGen
	// HostString is a string as the host sees it.
	HostString = object.HostString
)

// Runtime limits and sentinels.
const (
	// MaxCallDepth is how deeply calls may nest before a call fails with a
	// RangeError instead of exhausting the Go stack.
	MaxCallDepth = 512
	// DefaultMaxValueDepth is the default nesting limit for walks over values,
	// such as string conversion of nested arrays.
	DefaultMaxValueDepth = 64
	// NoObject is an object id that names no object, for optional realm slots.
	NoObject value.Id = math.MaxUint32
	// initialHeapCapacity is the heap's starting capacity.
	initialHeapCapacity = 64
)

// Fixed error messages.
const (
	restrictedMessage    = "'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions."
	callDepthMessage     = "Maximum call stack size exceeded"
	invalidLengthMessage = "Invalid array length"
	symbolStringMessage  = "Cannot convert a Symbol value to a string"
)

// ---------------------------------------------------------------------------
// Results and thrown values
// ---------------------------------------------------------------------------

// Result is the outcome of running code a program can observe: a value, or,
// when Threw is set, the value thrown.
type Result struct {
	Value value.Value
	Threw bool
}

// OkResult returns a successful Result holding v.
func OkResult(v value.Value) Result { return Result{Value: v} }

// ErrResult returns a Result that throws e.
func ErrResult(e value.Value) Result { return Result{Value: e, Threw: true} }

// IsErr reports whether r is a throw.
func (r Result) IsErr() bool { return r.Threw }

// Err returns r's thrown value as an error, or nil when r succeeded.
func (r Result) Err() error {
	if !r.Threw {
		return nil
	}
	return &Thrown{Value: r.Value}
}

// Thrown carries a thrown program value through Go code as an error.
type Thrown struct {
	Value value.Value
}

// Error describes the thrown value for Go diagnostics.
func (t *Thrown) Error() string {
	return "isojs: thrown " + t.Value.String()
}

// throwErr wraps a thrown value as an error.
func throwErr(v value.Value) error { return &Thrown{Value: v} }

// ThrownValue returns the program value err carries; an error that is not a
// *Thrown becomes an Error object with its text.
func (vm *VM) ThrownValue(err error) value.Value {
	var t *Thrown
	if errors.As(err, &t) {
		return t.Value
	}
	return vm.ErrorVal("Error", err.Error())
}

// resultOf joins a value and an error into a Result.
func (vm *VM) resultOf(v value.Value, err error) Result {
	if err != nil {
		return ErrResult(vm.ThrownValue(err))
	}
	return OkResult(v)
}

// NativeFn is a function implemented in Go: built-ins, and the bodies of the
// functions NewFunction makes. callee is the function object being called.
type NativeFn func(vm *VM, this value.Value, args []value.Value, callee value.Id) Result

// Arg returns args[i], or undefined when absent.
func Arg(args []value.Value, i int) value.Value {
	if i < len(args) {
		return args[i]
	}
	return value.Undef()
}

// sameNative reports whether a native object's function is target.
func sameNative(f object.NativeFn, target NativeFn) bool {
	fn, ok := f.(NativeFn)
	if !ok || fn == nil {
		return false
	}
	return reflect.ValueOf(fn).Pointer() == reflect.ValueOf(target).Pointer()
}

// Optional is a value that may be absent.
type Optional[T any] struct {
	Val T
	Ok  bool
}

// Some returns a present Optional holding v.
func Some[T any](v T) Optional[T] { return Optional[T]{Val: v, Ok: true} }

// Or returns the held value, or fallback when absent.
func (o Optional[T]) Or(fallback T) T {
	if o.Ok {
		return o.Val
	}
	return fallback
}

// ---------------------------------------------------------------------------
// Strings and atoms
// ---------------------------------------------------------------------------

// wellKnownSymbolNames are the descriptions of the well-known symbols, which
// occupy the lowest atoms.
var wellKnownSymbolNames = [...]string{
	object.SymIterator:      "Symbol.iterator",
	object.SymAsyncIterator: "Symbol.asyncIterator",
	object.SymToStringTag:   "Symbol.toStringTag",
	object.SymToPrimitive:   "Symbol.toPrimitive",
}

// Strings is the string table. String ids and atoms share one numbering: an
// interned string's id is its atom, and the lowest ids are the well-known
// symbols' descriptions, which interning never returns.
type Strings struct {
	texts []string
	atoms map[string]object.Atom
}

// NewStrings returns a table holding only the well-known symbols.
func NewStrings() *Strings {
	s := &Strings{atoms: make(map[string]object.Atom)}
	s.texts = append(s.texts, wellKnownSymbolNames[:]...)
	return s
}

// Intern returns the atom for text, adding it if new.
func (s *Strings) Intern(text string) object.Atom {
	if a, ok := s.atoms[text]; ok {
		return a
	}
	a := object.Atom(len(s.texts))
	s.texts = append(s.texts, text)
	s.atoms[text] = a
	return a
}

// InternStatic interns a name fixed in the source, such as a property name a
// built-in reads; it gives the same atom Intern does.
func (s *Strings) InternStatic(text string) object.Atom { return s.Intern(text) }

// Lookup returns the atom of text if it was interned.
func (s *Strings) Lookup(text string) (object.Atom, bool) {
	a, ok := s.atoms[text]
	return a, ok
}

// Alloc stores text as a new string without interning it.
func (s *Strings) Alloc(text string) value.StrId {
	id := value.StrId(len(s.texts))
	s.texts = append(s.texts, text)
	return id
}

// Text returns the text of a string id, or "" for an unknown id.
func (s *Strings) Text(id value.StrId) string {
	if int(id) < len(s.texts) {
		return s.texts[id]
	}
	return ""
}

// KeyText returns a property key as messages show it: a string key's text,
// or Symbol(description) for a symbol.
func (s *Strings) KeyText(a object.Atom) string {
	if IsSymbolAtom(a) {
		return "Symbol(" + s.texts[a] + ")"
	}
	return s.Text(a)
}

// Index returns the array index a key names, if it is a canonical one.
func (s *Strings) Index(a object.Atom) (uint32, bool) {
	if IsSymbolAtom(a) {
		return 0, false
	}
	return value.IndexOfKey(s.Text(a))
}

// IsSymbolAtom reports whether a is a well-known symbol's atom.
func IsSymbolAtom(a object.Atom) bool { return a <= object.SymLast }

// Names holds atoms the core uses often.
type Names struct {
	Message, Name, Stack, Then, ToJSON, Value, Done, Next, Return, Throw object.Atom
	Size, Length, Description, Get, Set, Writable, Enumerable            object.Atom
	Configurable, Proto, Constructor, Prototype, Status, Reason          object.Atom
	// AsyncIterator and Iterator are the well-known symbol keys.
	AsyncIterator, Iterator object.Atom
}

// newNames interns the common names.
func newNames(s *Strings) Names {
	return Names{
		Message:       s.InternStatic("message"),
		Name:          s.InternStatic("name"),
		Stack:         s.InternStatic("stack"),
		Then:          s.InternStatic("then"),
		ToJSON:        s.InternStatic("toJSON"),
		Value:         s.InternStatic("value"),
		Done:          s.InternStatic("done"),
		Next:          s.InternStatic("next"),
		Return:        s.InternStatic("return"),
		Throw:         s.InternStatic("throw"),
		Size:          s.InternStatic("size"),
		Length:        s.InternStatic("length"),
		Description:   s.InternStatic("description"),
		Get:           s.InternStatic("get"),
		Set:           s.InternStatic("set"),
		Writable:      s.InternStatic("writable"),
		Enumerable:    s.InternStatic("enumerable"),
		Configurable:  s.InternStatic("configurable"),
		Proto:         s.InternStatic("__proto__"),
		Constructor:   s.InternStatic("constructor"),
		Prototype:     s.InternStatic("prototype"),
		Status:        s.InternStatic("status"),
		Reason:        s.InternStatic("reason"),
		AsyncIterator: object.SymAsyncIterator,
		Iterator:      object.SymIterator,
	}
}

// Realm holds the ids of the intrinsic prototypes.
type Realm struct {
	ObjectProto, ArrayProto, FunctionProto, PromiseProto     value.Id
	ErrorProto, TypeErrorProto, RangeErrorProto, SymbolProto value.Id
	DateProto, AsyncGenProto, AsyncFromSyncProto             value.Id
	AsyncIterProto                                           value.Id
	// URLProto is the URL prototype, whose built-in accessors have setters;
	// NoObject when the realm has none.
	URLProto value.Id
	// PromiseThen is the intrinsic Promise.prototype.then, which a thenable
	// promise is adopted through directly; NoObject when not installed.
	PromiseThen value.Id
	// AsyncGenFunctionProto and AsyncFunctionProto are made by
	// SetupAsyncIteration; NoObject before.
	AsyncGenFunctionProto, AsyncFunctionProto value.Id
	// GeneratorFunctionProto and GeneratorProto, when both are installed,
	// are linked by SetupAsyncIteration; NoObject when absent.
	GeneratorFunctionProto, GeneratorProto value.Id
}

// ---------------------------------------------------------------------------
// Host-facing configuration and data
// ---------------------------------------------------------------------------

// TranslateFunctions selects how functions cross to the host.
type TranslateFunctions uint8

// Function translations.
const (
	// TranslateFunctionsOmit leaves functions out.
	TranslateFunctionsOmit TranslateFunctions = iota
	// TranslateFunctionsMarker gives the host a function marker.
	TranslateFunctionsMarker
)

// TranslatePromises selects how promises cross to the host.
type TranslatePromises uint8

// Promise translations.
const (
	// TranslatePromisesOpaque passes promises as opaque values.
	TranslatePromisesOpaque TranslatePromises = iota
	// TranslatePromisesAwait settles promises before they cross.
	TranslatePromisesAwait
)

// CrossState is where a crossing to the host stands.
type CrossState uint8

// Crossing states.
const (
	// CrossIdle has no crossing in progress.
	CrossIdle CrossState = iota
	// CrossWaiting waits on the host's answer.
	CrossWaiting
	// CrossSettled has the host's answer in CrossResult.
	CrossSettled
)

// CrossResult is the host's answer to a crossing: data, or a failure message.
type CrossResult struct {
	Data    Data
	Failed  bool
	Message string
}

// DataKind is the kind of a host JSON value.
type DataKind uint8

// Host JSON kinds.
const (
	DataNull DataKind = iota
	DataBool
	DataNumber
	DataString
	DataArray
	DataObject
	// DataFunctionMarker stands for a function under TranslateFunctionsMarker.
	DataFunctionMarker
)

// Data is a JSON-shaped value exchanged with the host.
type Data struct {
	Kind   DataKind
	Bool   bool
	Number float64
	String string
	Items  []Data
	Fields []DataField
}

// DataField is one field of a DataObject, in order.
type DataField struct {
	Key   string
	Value Data
}

// ---------------------------------------------------------------------------
// Jobs
// ---------------------------------------------------------------------------

// Job is a queued unit of work, run by RunJob: a call (JobCall, the zero
// kind), a promise reaction with the outcome it reacts to (JobReaction), or a
// thenable's adoption by a promise (JobThenable).
type Job struct {
	Kind JobKind

	// Callee, This, and Args are a JobCall's call.
	Callee value.Value
	This   value.Value
	Args   []value.Value

	// Reaction and Outcome are a JobReaction's reaction and what it reacts to.
	Reaction Reaction
	Outcome  Result

	// Promise adopts Thenable in a JobThenable, through Then; an undefined
	// Then means a program getter for then must be called first.
	Promise  value.Id
	Thenable value.Value
	Then     value.Value
}

// ---------------------------------------------------------------------------
// The VM
// ---------------------------------------------------------------------------

// VM is one run's state: its heap, strings, realm, native frames, and jobs.
type VM struct {
	// Heap holds every object; an Id indexes it.
	Heap []object.Obj
	// Strings is the string and atom table.
	Strings *Strings
	// Names are the common atoms.
	Names Names
	// Realm holds the intrinsic prototypes.
	Realm Realm

	// Stack holds the slots of native frames and the calls they make.
	Stack  []value.Slot
	frames []activeFrame

	// Jobs is the queue DrainJobs runs.
	Jobs []Job
	// UnhandledRejections are promises rejected with no handler yet.
	UnhandledRejections []value.Id

	// Reads holds the program getters built-ins read ahead.
	Reads Reads
	// OpAccess is set while an instruction reads or writes, so a program
	// accessor met is left in GetterHit or SetterHit for it to call.
	OpAccess bool
	// GetterHit is the program getter an OpAccess read met, or undefined.
	GetterHit value.Value
	// SetterHit is the program setter an OpAccess write met, or undefined.
	SetterHit value.Value
	// RestrictedHit is set when a read met a restricted accessor.
	RestrictedHit bool
	// Restartable is set while the running built-in may run again once the
	// getters it asks for are read ahead.
	Restartable bool
	// ReadRequest holds the getters such a built-in asked to read ahead.
	ReadRequest []MissingRead

	// MaxValueDepth bounds walks over nested values.
	MaxValueDepth int
	// BigIntHasToJSON is set once a program gives BigInt a toJSON.
	BigIntHasToJSON bool
	// TranslateFunctions selects how functions cross to the host.
	TranslateFunctions TranslateFunctions
	// TranslatePromises selects how promises cross to the host.
	TranslatePromises TranslatePromises
	// CrossState is where the current host crossing stands.
	CrossState CrossState
	// CrossResult is the host's answer once CrossState is CrossSettled.
	CrossResult CrossResult
	// AsyncWaitPending is set while the run waits on a pending host call.
	AsyncWaitPending bool

	// ResumeCoroutine resumes the suspended coroutine c with the outcome of
	// the value it awaited; the interpreter installs it.
	ResumeCoroutine func(vm *VM, c uint32, outcome Result) Result
	// RunAsyncGenerator runs async generator g's body on a request of kind
	// (ReqNext, ReqThrow, or ReqReturn) with outcome; resumed is set when
	// the body continues from an await. The interpreter installs it.
	RunAsyncGenerator func(vm *VM, g value.Id, kind uint8, outcome Result, resumed bool) Result
	// ProgramOutcome is the outcome of the program's own promise, once a
	// ReactionProgram reaction has run.
	ProgramOutcome Optional[Result]
	// ResultData is the program's result as host JSON, once it has crossed.
	ResultData Optional[Data]
	// Fatal is set once the run has failed past recovery; errors met while
	// it is set are passed on rather than becoming the program's outcome.
	Fatal Optional[value.Value]

	// Park is set by a native that asks the interpreter to park the frames
	// up to the nearest async function, which resume as coroutine
	// ParkCoroutine.
	Park bool
	// ParkCoroutine is the coroutine parked frames resume as.
	ParkCoroutine uint32
	// FuelCount is the fuel the run has spent, in the units bytecode spends.
	FuelCount uint64

	// SessionActive is set while the run is a session's, whose top level
	// returns its exports instead of a result.
	SessionActive bool
	// SessionExports holds a session's exports once its top level returned.
	SessionExports Optional[value.Value]

	// Parkable returns the coroutine the running frames can park as, or
	// false when they cannot park; the interpreter installs it.
	Parkable func(vm *VM) (uint32, bool)
	// CallNamespace calls the host function the namespace ns names, with
	// args; callee is the namespace value. The host installs it.
	CallNamespace func(vm *VM, ns value.Id, args []value.Value, callee value.Value) Result
	// ExoticJSONValue gives the JSON value of a standard-library object
	// (bytes, URLSearchParams, Headers); boundary is set when it crosses to
	// the host. The standard library installs it.
	ExoticJSONValue func(vm *VM, v value.Value, boundary bool) Result
	// ExoticGet reads a built-in accessor property of a standard-library
	// object (RegExp, Date, URL, bytes, etc.); returns false when not served.
	ExoticGet func(vm *VM, id value.Id, key object.Atom) (value.Value, bool)
	// BytesIndexLen returns the element count of a KindBytes view, or 0 for
	// non-indexed byte buffers.
	BytesIndexLen func(vm *VM, id value.Id) int
	// NamespaceNames returns the exported property keys of a KindNamespace.
	NamespaceNames func(vm *VM, id value.Id) []object.Atom
	// DateISOString formats a time value as Date.prototype.toISOString does.
	DateISOString func(t float64) string

	callDepth int
}

// NewVM returns a VM with its realm's intrinsic prototypes made.
func NewVM() *VM {
	strs := NewStrings()
	vm := &VM{
		Heap:          make([]object.Obj, 0, initialHeapCapacity),
		Strings:       strs,
		Names:         newNames(strs),
		MaxValueDepth: DefaultMaxValueDepth,
		DateISOString: DefaultDateISOString,
	}
	vm.initRealm()
	return vm
}

// Fuel spends n units of the run's fuel.
func (vm *VM) Fuel(n uint64) { vm.FuelCount += n }

// DefaultDateISOString formats a finite time value, in milliseconds since
// the epoch, as Date.prototype.toISOString does: YYYY-MM-DDTHH:mm:ss.sssZ,
// with a signed six-digit year outside 0000 to 9999.
func DefaultDateISOString(t float64) string {
	tm := time.UnixMilli(int64(t)).UTC()
	rest := tm.Format("-01-02T15:04:05.000Z")
	switch year := tm.Year(); {
	case year < 0:
		return fmt.Sprintf("-%06d%s", -year, rest)
	case year > 9999:
		return fmt.Sprintf("+%06d%s", year, rest)
	default:
		return fmt.Sprintf("%04d%s", year, rest)
	}
}

// dateISOString formats t with the installed DateISOString, or the default.
func (vm *VM) dateISOString(t float64) string {
	if vm.DateISOString != nil {
		return vm.DateISOString(t)
	}
	return DefaultDateISOString(t)
}

// initRealm makes the intrinsic prototypes and their built-in properties.
func (vm *VM) initRealm() {
	r := &vm.Realm
	r.URLProto = NoObject
	r.PromiseThen = NoObject
	r.AsyncGenFunctionProto, r.AsyncFunctionProto = NoObject, NoObject
	r.GeneratorFunctionProto, r.GeneratorProto = NoObject, NoObject

	// Object.prototype heads every chain; Function.prototype is callable.
	r.ObjectProto = vm.Alloc(object.NewObj(nil, &object.KindOrdinary{}))
	r.FunctionProto = vm.Alloc(object.NewObj(idPtr(r.ObjectProto), &object.KindNative{
		F:    NativeFn(func(*VM, value.Value, []value.Value, value.Id) Result { return OkResult(value.Undef()) }),
		Name: vm.Strings.InternStatic(""),
	}))
	r.ArrayProto = vm.Alloc(object.NewObj(idPtr(r.ObjectProto), &object.KindArray{}))

	// Error prototypes carry their name and an empty message.
	r.ErrorProto = vm.newErrorProto(r.ObjectProto, "Error")
	r.TypeErrorProto = vm.newErrorProto(r.ErrorProto, "TypeError")
	r.RangeErrorProto = vm.newErrorProto(r.ErrorProto, "RangeError")

	// Other intrinsic prototypes are ordinary objects.
	r.PromiseProto = vm.newOrdinary(r.ObjectProto)
	r.PromiseThen = vm.NewNative(promiseProtoThen, value.Undef(), vm.Names.Then, 2)
	vm.Heap[r.PromiseProto].Props.PushNew(vm.Names.Then, value.ObjVal(r.PromiseThen), object.FlagHidden)
	r.SymbolProto = vm.newOrdinary(r.ObjectProto)
	r.DateProto = vm.newOrdinary(r.ObjectProto)
	r.AsyncIterProto = vm.newOrdinary(r.ObjectProto)
	r.AsyncGenProto = vm.newOrdinary(r.AsyncIterProto)
	r.AsyncFromSyncProto = vm.newOrdinary(r.AsyncIterProto)

	// Symbol.prototype.description is a built-in accessor.
	vm.DefineBuiltinAccessor(r.SymbolProto, vm.Names.Description)

	// Function.prototype's caller and arguments always throw.
	restricted := value.ObjVal(vm.NewNative(RestrictedAccessor, value.Undef(), vm.Strings.InternStatic(""), 0))
	for _, name := range []string{"caller", "arguments"} {
		key := vm.Strings.InternStatic(name)
		vm.Heap[r.FunctionProto].Props.PushNew(key, vm.NewPair(restricted, restricted), object.FlagAccessor)
	}
}

// newOrdinary allocates an ordinary object with the given prototype.
func (vm *VM) newOrdinary(proto value.Id) value.Id {
	return vm.Alloc(object.NewObj(idPtr(proto), &object.KindOrdinary{}))
}

// newErrorProto allocates an error prototype with its name and message.
func (vm *VM) newErrorProto(proto value.Id, name string) value.Id {
	id := vm.newOrdinary(proto)
	props := &vm.Heap[id].Props
	props.PushNew(vm.Names.Name, vm.StaticStr(name), object.FlagHidden)
	props.PushNew(vm.Names.Message, vm.StaticStr(""), object.FlagHidden)
	return id
}

// promiseProtoThen is the intrinsic Promise.prototype.then method.
func promiseProtoThen(vm *VM, this value.Value, args []value.Value, _ value.Id) Result {
	// Reject non-promise receivers before attaching the reaction.
	p, ok := vm.AsPromise(this)
	if !ok {
		return ErrResult(vm.TypeError("Promise.prototype.then requires a Promise."))
	}
	derived := vm.NewPromise()
	vm.PerformThen(p, ThenReaction(Arg(args, 0), Arg(args, 1), derived))
	return OkResult(value.ObjVal(derived))
}

// idPtr returns a pointer to a copy of id, for an object's prototype.
func idPtr(id value.Id) *value.Id { return &id }

// Alloc adds obj to the heap and returns its id.
func (vm *VM) Alloc(obj object.Obj) value.Id {
	vm.Heap = append(vm.Heap, obj)
	return value.Id(len(vm.Heap) - 1)
}

// NewObject allocates an empty ordinary object inheriting Object.prototype.
func (vm *VM) NewObject() value.Id { return vm.newOrdinary(vm.Realm.ObjectProto) }

// NewArray allocates an array holding a copy of items.
func (vm *VM) NewArray(items []value.Value) value.Id {
	elems := make([]value.Value, len(items))
	copy(elems, items)
	for _, v := range elems {
		vm.markContained(v)
	}
	return vm.Alloc(object.NewObj(idPtr(vm.Realm.ArrayProto), &object.KindArray{Items: elems}))
}

// NewFunction makes a function a program sees as one of its own (a program
// function, which built-ins may not call), whose body is fn.
func (vm *VM) NewFunction(name string, fn NativeFn) value.Value {
	closure := &object.Closure{
		Proto: &object.FuncProto{Name: name, Code: fn},
		This:  value.Undef(),
		Home:  value.Undef(),
	}
	return value.ObjVal(vm.Alloc(object.NewObj(idPtr(vm.Realm.FunctionProto), &object.KindClosure{Closure: closure})))
}

// NewNative makes a built-in function with its data, name, and length.
func (vm *VM) NewNative(fn NativeFn, data value.Value, name object.Atom, length uint8) value.Id {
	return vm.Alloc(object.NewObj(idPtr(vm.Realm.FunctionProto), &object.KindNative{
		F:      fn,
		Data:   data,
		Name:   name,
		Length: length,
	}))
}

// DefineBuiltinAccessor installs a built-in accessor key on id: a property
// whose halves are made as companions when a program first describes it.
func (vm *VM) DefineBuiltinAccessor(id value.Id, key object.Atom) {
	props := &vm.Heap[id].Props
	if i, ok := props.Find(key); ok {
		p := &(*props.Items.Own())[i]
		p.SetValue(value.Uninit())
		p.Flags = 0
		return
	}
	props.PushNew(key, value.Uninit(), 0)
}

// markContained records that v was stored in a data container.
func (vm *VM) markContained(v value.Value) {
	if id, ok := v.AsObj(); ok {
		vm.Heap[id].Contained = true
	}
}

// Text returns a string id's text.
func (vm *VM) Text(id value.StrId) string { return vm.Strings.Text(id) }

// KeyText returns a property key as messages show it.
func (vm *VM) KeyText(a object.Atom) string { return vm.Strings.KeyText(a) }

// StaticStr returns the interned string value of s.
func (vm *VM) StaticStr(s string) value.Value { return value.StrVal(vm.Strings.Intern(s)) }

// AllocStr returns a new string value holding s.
func (vm *VM) AllocStr(s string) value.Value { return value.StrVal(vm.Strings.Alloc(s)) }

// AtomVal returns a property key as a value: a string, or a symbol.
func (vm *VM) AtomVal(a object.Atom) value.Value {
	if IsSymbolAtom(a) {
		return value.SymVal(a)
	}
	return value.StrVal(a)
}

// AllocBigInt stores a copy of n in the heap and returns its BigInt value.
func (vm *VM) AllocBigInt(n *big.Int) value.Value {
	payload := &object.Payload{Data: new(big.Int).Set(n)}
	return value.BigVal(vm.Alloc(object.NewObj(nil, &object.KindBigInt{Num: payload})))
}

// BigIntVal returns the integer of a BigInt heap id, or nil if id is not one.
func (vm *VM) BigIntVal(id value.Id) *big.Int {
	if int(id) >= len(vm.Heap) {
		return nil
	}
	k, ok := vm.Heap[id].Kind.(*object.KindBigInt)
	if !ok || k.Num == nil {
		return nil
	}
	n, _ := k.Num.Data.(*big.Int)
	return n
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// ErrorVal makes an error object of the named kind with msg as its message.
func (vm *VM) ErrorVal(kind, msg string) value.Value {
	proto := vm.Realm.ErrorProto
	switch kind {
	case "TypeError":
		proto = vm.Realm.TypeErrorProto
	case "RangeError":
		proto = vm.Realm.RangeErrorProto
	}
	id := vm.Alloc(object.NewObj(idPtr(proto), &object.KindError{}))
	props := &vm.Heap[id].Props
	if proto == vm.Realm.ErrorProto && kind != "Error" {
		props.PushNew(vm.Names.Name, vm.StaticStr(kind), object.FlagHidden)
	}
	props.PushNew(vm.Names.Message, vm.AllocStr(msg), object.FlagHidden)
	return value.ObjVal(id)
}

// TypeError makes a TypeError with msg.
func (vm *VM) TypeError(msg string) value.Value { return vm.ErrorVal("TypeError", msg) }

// RangeError makes a RangeError with msg.
func (vm *VM) RangeError(msg string) value.Value { return vm.ErrorVal("RangeError", msg) }

// typeErr makes a TypeError as an error.
func (vm *VM) typeErr(format string, args ...any) error {
	return throwErr(vm.TypeError(fmt.Sprintf(format, args...)))
}

// restrictedError is the error a restricted accessor throws.
func (vm *VM) restrictedError() value.Value { return vm.TypeError(restrictedMessage) }

// ---------------------------------------------------------------------------
// Object inspection
// ---------------------------------------------------------------------------

// protoOf returns id's prototype, if any.
func (vm *VM) protoOf(id value.Id) (value.Id, bool) {
	if p := vm.Heap[id].Proto; p != nil {
		return *p, true
	}
	return 0, false
}

// IsCallable reports whether v is a function.
func (vm *VM) IsCallable(v value.Value) bool {
	id, ok := v.AsObj()
	return ok && vm.Heap[id].IsCallable()
}

// IsArray reports whether v is an array.
func (vm *VM) IsArray(v value.Value) bool {
	id, ok := v.AsObj()
	if !ok {
		return false
	}
	_, isArray := vm.Heap[id].Kind.(*object.KindArray)
	return isArray
}

// IsNamespace reports whether id is a host namespace reference.
func (vm *VM) IsNamespace(id value.Id) bool {
	_, ok := vm.Heap[id].Kind.(*object.KindNamespace)
	return ok
}

// isFunction reports whether id is a closure or native, whose name and
// length are built in.
func (vm *VM) isFunction(id value.Id) bool {
	switch vm.Heap[id].Kind.(type) {
	case *object.KindClosure, *object.KindNative:
		return true
	}
	return false
}

// ArrayLen returns an array's or arguments object's length, or 0 otherwise.
func (vm *VM) ArrayLen(id value.Id) int {
	o := &vm.Heap[id]
	switch k := o.Kind.(type) {
	case *object.KindArray:
		if o.Flags&object.FlagSparse != 0 {
			if v, ok := o.Props.Get(vm.Names.Length); ok && v.Kind == value.KindNum {
				return int(v.Num)
			}
		}
		return len(k.Items)
	case *object.KindArguments:
		return len(k.Items)
	}
	return 0
}

// functionName returns a function's built-in name.
func (vm *VM) functionName(id value.Id) string {
	switch k := vm.Heap[id].Kind.(type) {
	case *object.KindNative:
		return vm.KeyText(k.Name)
	case *object.KindClosure:
		if k.Closure != nil && k.Closure.Proto != nil {
			return k.Closure.Proto.Name
		}
	}
	return ""
}

// functionLength returns a function's built-in length.
func (vm *VM) functionLength(id value.Id) int {
	if k, ok := vm.Heap[id].Kind.(*object.KindNative); ok {
		return int(k.Length)
	}
	return 0
}

// builtinFunctionKey reports whether key is a function's built-in name or
// length that id still has and has not shadowed with its own property.
func (vm *VM) builtinFunctionKey(id value.Id, key object.Atom) bool {
	if !vm.isFunction(id) {
		return false
	}
	o := &vm.Heap[id]
	if _, own := o.Props.Find(key); own {
		return false
	}
	return (key == vm.Names.Name && o.Flags&object.FlagNameDeleted == 0) ||
		(key == vm.Names.Length && o.Flags&object.FlagLengthDeleted == 0)
}

// virtualGet reads a property held outside the props: an array's or
// arguments object's elements and length, or a function's name and length.
func (vm *VM) virtualGet(id value.Id, key object.Atom) (value.Value, bool) {
	o := &vm.Heap[id]
	switch k := o.Kind.(type) {
	case *object.KindArray:
		if i, ok := vm.Strings.Index(key); ok {
			if int(i) < len(k.Items) && k.Items[i].Kind != value.KindUninit {
				return k.Items[i], true
			}
			return value.Undef(), false
		}
		if key == vm.Names.Length && o.Flags&object.FlagSparse == 0 {
			return value.NumVal(float64(len(k.Items))), true
		}
	case *object.KindArguments:
		if i, ok := vm.Strings.Index(key); ok && int(i) < len(k.Items) && k.Items[i].Kind != value.KindUninit {
			return k.Items[i], true
		}
		if key == vm.Names.Length {
			if _, own := o.Props.Find(key); !own {
				return value.NumVal(float64(len(k.Items))), true
			}
		}
	case *object.KindClosure, *object.KindNative:
		if vm.builtinFunctionKey(id, key) {
			if key == vm.Names.Name {
				return vm.StaticStr(vm.functionName(id)), true
			}
			return value.NumVal(float64(vm.functionLength(id))), true
		}
	}
	return value.Undef(), false
}

// HasOwn reports whether id has an own property key.
func (vm *VM) HasOwn(id value.Id, key object.Atom) bool {
	if _, ok := vm.virtualGet(id, key); ok {
		return true
	}
	_, ok := vm.Heap[id].Props.Find(key)
	return ok
}

// HasKey reports whether key is on id or its prototype chain.
func (vm *VM) HasKey(id value.Id, key object.Atom) bool {
	for cur, ok := id, true; ok; cur, ok = vm.protoOf(cur) {
		if vm.HasOwn(cur, key) {
			return true
		}
	}
	return false
}

// OwnKeys returns id's own enumerable string keys in property order.
func (vm *VM) OwnKeys(id value.Id) []object.Atom {
	var out []object.Atom
	for _, k := range vm.OwnPropertyKeys(id) {
		if IsSymbolAtom(k) {
			continue
		}
		if slot, ok := vm.OwnSlotOf(id, k); ok && slot.Enumerable {
			out = append(out, k)
		}
	}
	return out
}

// Entry is one own property's key and value.
type Entry struct {
	Key   object.Atom
	Value value.Value
}

// OwnEntries returns id's own enumerable string-keyed properties and their
// values, read with GetObj.
func (vm *VM) OwnEntries(id value.Id) []Entry {
	keys := vm.OwnKeys(id)
	out := make([]Entry, 0, len(keys))
	for _, k := range keys {
		out = append(out, Entry{Key: k, Value: vm.GetObj(id, k)})
	}
	return out
}

// ---------------------------------------------------------------------------
// Reading properties
// ---------------------------------------------------------------------------

// GetObj is [[Get]] of key on id, with id as the receiver, as a built-in
// reads: it runs no program code. A program getter gives what AccessorRead
// gives. It returns Uninit for a built-in accessor that does not serve the
// receiver or a restricted one (which sets RestrictedHit).
func (vm *VM) GetObj(id value.Id, key object.Atom) value.Value {
	return vm.getFrom(id, value.ObjVal(id), key)
}

// getFrom reads key along the chain from start, for receiver.
func (vm *VM) getFrom(start value.Id, receiver value.Value, key object.Atom) value.Value {
	for cur, ok := start, true; ok; cur, ok = vm.protoOf(cur) {
		if v, found := vm.ownGet(cur, receiver, key); found {
			return v
		}
	}
	return value.Undef()
}

// ownGet reads id's own property key for receiver.
func (vm *VM) ownGet(id value.Id, receiver value.Value, key object.Atom) (value.Value, bool) {
	if v, ok := vm.virtualGet(id, key); ok {
		return v, true
	}
	p, ok := vm.Heap[id].Props.Prop(key)
	if !ok {
		return value.Undef(), false
	}
	switch {
	case p.Flags&object.FlagAccessor != 0:
		return vm.AccessorRead(p.Value(), receiver, key), true
	case p.Flags&object.FlagPendingStack != 0:
		vm.fixStack(id, key)
		v, _ := vm.Heap[id].Props.Get(key)
		return v, true
	case p.Value().Kind == value.KindUninit:
		return vm.CompanionValue(receiver, key), true
	}
	return p.Value(), true
}

// fixStack completes an error's pending stack: its header, then its frames.
func (vm *VM) fixStack(id value.Id, key object.Atom) {
	props := &vm.Heap[id].Props
	i, ok := props.Find(key)
	if !ok {
		return
	}
	lines := (*props.Items.Own())[i].Value()
	header, err := vm.ToString(value.ObjVal(id))
	if err != nil {
		header = "Error"
	}
	text := header
	if lines.Kind == value.KindStr && vm.Text(lines.Str) != "" {
		text += "\n" + vm.Text(lines.Str)
	}
	p := &(*vm.Heap[id].Props.Items.Own())[i]
	p.SetValue(vm.AllocStr(text))
	p.Flags &^= object.FlagPendingStack
}

// primitiveStart returns the object a primitive's property read starts at.
func (vm *VM) primitiveStart(v value.Value) value.Id {
	if v.Kind == value.KindSym {
		return vm.Realm.SymbolProto
	}
	return vm.Realm.ObjectProto
}

// Get is [[Get]] of key on any value: an object's own chain, a string's
// length and characters, and other primitives through their prototype.
func (vm *VM) Get(v value.Value, key object.Atom) Result {
	switch v.Kind {
	case value.KindUndef, value.KindNull, value.KindUninit:
		return ErrResult(vm.TypeError(fmt.Sprintf("Cannot read properties of %s (reading '%s')", vm.TypeOfName(v), vm.KeyText(key))))
	case value.KindObj:
		return vm.checkedGet(v.Obj, v, key)
	case value.KindStr:
		units := utf16.Encode([]rune(vm.Text(v.Str)))
		if key == vm.Names.Length {
			return OkResult(value.NumVal(float64(len(units))))
		}
		if i, ok := vm.Strings.Index(key); ok && int(i) < len(units) {
			return OkResult(vm.AllocStr(string(utf16.Decode(units[i : i+1]))))
		}
	}
	return vm.checkedGet(vm.primitiveStart(v), v, key)
}

// checkedGet reads key from start for receiver, failing for a built-in
// accessor that refuses the receiver.
func (vm *VM) checkedGet(start value.Id, receiver value.Value, key object.Atom) Result {
	got := vm.getFrom(start, receiver, key)
	if got.Kind == value.KindUninit {
		return ErrResult(vm.ThrownValue(vm.refusedRead(start, receiver, key)))
	}
	return OkResult(got)
}

// refusedRead is the error for a read a built-in accessor refused.
func (vm *VM) refusedRead(start value.Id, receiver value.Value, key object.Atom) error {
	if vm.RestrictedHit {
		vm.RestrictedHit = false
		return throwErr(vm.restrictedError())
	}
	return throwErr(vm.companionError(vm.accessorOwner(start, key), key, receiver))
}

// accessorOwner returns the object on start's chain holding key.
func (vm *VM) accessorOwner(start value.Id, key object.Atom) value.Id {
	for cur, ok := start, true; ok; cur, ok = vm.protoOf(cur) {
		if _, own := vm.Heap[cur].Props.Find(key); own {
			return cur
		}
	}
	return start
}

// GetElem is Get with a computed key.
func (vm *VM) GetElem(o, k value.Value) Result {
	key, err := vm.ToPropertyKey(k)
	if err != nil {
		return ErrResult(vm.ThrownValue(err))
	}
	return vm.Get(o, key)
}

// ---------------------------------------------------------------------------
// Writing properties
// ---------------------------------------------------------------------------

// Define makes key an own enumerable, writable, configurable data property
// of id holding v, replacing what was there. An array's element past its end
// grows the array, holes filling the gap.
func (vm *VM) Define(id value.Id, key object.Atom, v value.Value) {
	vm.markContained(v)
	o := &vm.Heap[id]
	if arr, ok := o.Kind.(*object.KindArray); ok && o.Flags&object.FlagSparse == 0 {
		if i, isIndex := vm.Strings.Index(key); isIndex {
			setElement(arr, int(i), v)
			return
		}
	}
	o.Props.DefineField(key, v)
}

// setElement stores v at index i, growing the array with holes as needed.
func setElement(arr *object.KindArray, i int, v value.Value) {
	for len(arr.Items) < i {
		arr.Items = append(arr.Items, value.Uninit())
	}
	if i == len(arr.Items) {
		arr.Items = append(arr.Items, v)
		return
	}
	arr.Items[i] = v
}

// setArrayLength truncates an array, or grows it with holes.
func (vm *VM) setArrayLength(id value.Id, v value.Value) error {
	n := v.AsNum()
	if n < 0 || n != math.Trunc(n) || n >= math.MaxUint32 {
		return throwErr(vm.RangeError(invalidLengthMessage))
	}
	arr, ok := vm.Heap[id].Kind.(*object.KindArray)
	if !ok {
		return nil
	}
	length := int(n)
	if length < len(arr.Items) {
		arr.Items = arr.Items[:length]
		return nil
	}
	for len(arr.Items) < length {
		arr.Items = append(arr.Items, value.Uninit())
	}
	return nil
}

// maxDenseLength is the longest sparse array Densify makes dense.
const maxDenseLength = 1 << 24

// Densify gives a sparse array all its elements as items again: the elements
// held as own properties move into its items, holes filling the rest, and its
// length is its items' again. An array too long to hold densely fails with a
// RangeError; anything but a sparse array is left alone. An element that is
// an accessor stays a property, over the hole beneath it.
func (vm *VM) Densify(id value.Id) error {
	o := &vm.Heap[id]
	arr, ok := o.Kind.(*object.KindArray)
	if !ok || o.Flags&object.FlagSparse == 0 {
		return nil
	}
	n := vm.ArrayLen(id)
	if n > maxDenseLength {
		return throwErr(vm.RangeError(invalidLengthMessage))
	}
	items := make([]value.Value, n)
	copied := copy(items, arr.Items)
	for i := copied; i < n; i++ {
		items[i] = value.Uninit()
	}
	var moved []object.Atom
	for _, p := range o.Props.Items.Slice() {
		if p.Key == vm.Names.Length {
			moved = append(moved, p.Key)
			continue
		}
		i, isIndex := vm.Strings.Index(p.Key)
		if !isIndex || int(i) >= n || p.Flags&object.FlagAccessor != 0 {
			continue
		}
		items[i] = p.Value()
		moved = append(moved, p.Key)
	}
	for _, k := range moved {
		o.Props.Remove(k)
	}
	arr.Items = items
	o.Flags &^= object.FlagSparse
	return nil
}

// foundKind classifies an own property a write meets.
type foundKind uint8

const (
	foundNone foundKind = iota
	foundData
	foundAccessor
	foundBuiltinAccessor
)

// foundProp is an own property as a write sees it.
type foundProp struct {
	kind     foundKind
	writable bool
	pair     object.Accessor
}

// findOwn classifies id's own property key without changing it.
func (vm *VM) findOwn(id value.Id, key object.Atom) foundProp {
	o := &vm.Heap[id]
	frozen := o.Flags&object.FlagFrozen != 0
	if _, ok := vm.virtualGet(id, key); ok {
		return foundProp{kind: foundData, writable: !frozen && !vm.isFunction(id)}
	}
	p, ok := o.Props.Prop(key)
	switch {
	case !ok:
		return foundProp{}
	case p.Flags&object.FlagAccessor != 0:
		return foundProp{kind: foundAccessor, pair: vm.Pair(p.Value())}
	case p.Value().Kind == value.KindUninit:
		return foundProp{kind: foundBuiltinAccessor}
	}
	return foundProp{kind: foundData, writable: p.Flags&object.FlagWritable != 0 && !frozen}
}

// SetObj is [[Set]] of key on id with id as the receiver.
func (vm *VM) SetObj(id value.Id, key object.Atom, v value.Value) error {
	return vm.setThrough(id, value.ObjVal(id), key, v)
}

// Set is [[Set]] of key on any value.
func (vm *VM) Set(o value.Value, key object.Atom, v value.Value) error {
	switch o.Kind {
	case value.KindUndef, value.KindNull, value.KindUninit:
		return vm.typeErr("Cannot set properties of %s (setting '%s')", vm.TypeOfName(o), vm.KeyText(key))
	case value.KindObj:
		return vm.setThrough(o.Obj, o, key, v)
	}
	return vm.setThrough(vm.primitiveStart(o), o, key, v)
}

// SetComputed is Set for a key that may have come from a bracket
// expression; computed only shapes diagnostics, which this core has none of.
func (vm *VM) SetComputed(o value.Value, key object.Atom, v value.Value, computed bool) error {
	_ = computed
	return vm.Set(o, key, v)
}

// SetElem is Set with a computed key.
func (vm *VM) SetElem(o, k, v value.Value) error {
	key, err := vm.ToPropertyKey(k)
	if err != nil {
		return err
	}
	return vm.Set(o, key, v)
}

// setThrough writes key for receiver, starting the search at start.
func (vm *VM) setThrough(start value.Id, receiver value.Value, key object.Atom, v value.Value) error {
	for cur, ok := start, true; ok; cur, ok = vm.protoOf(cur) {
		found := vm.findOwn(cur, key)
		switch found.kind {
		case foundNone:
			continue
		case foundAccessor:
			return vm.callSetter(found.pair.Set, receiver, key, v)
		case foundBuiltinAccessor:
			return vm.getterOnlyError(key)
		}

		// A data property: written in place when own, else shadowed.
		if !found.writable {
			return vm.typeErr("Cannot assign to read only property '%s' of %s", vm.KeyText(key), vm.TypeOfName(receiver))
		}
		if id, isObj := receiver.AsObj(); isObj && id == cur {
			return vm.writeOwn(cur, key, v)
		}
		break
	}
	return vm.addOwn(receiver, key, v)
}

// getterOnlyError is the error for writing an accessor without a setter.
func (vm *VM) getterOnlyError(key object.Atom) error {
	return vm.typeErr("Cannot set property %s of #<Object> which has only a getter", vm.KeyText(key))
}

// callSetter writes through an accessor's setter half.
func (vm *VM) callSetter(setter, receiver value.Value, key object.Atom, v value.Value) error {
	switch {
	case setter.Kind == value.KindUndef:
		return vm.getterOnlyError(key)
	case vm.IsRestricted(setter):
		return throwErr(vm.restrictedError())
	case vm.IsCompanion(setter):
		return vm.CallWithThis(setter, receiver, []value.Value{v}).Err()
	case vm.OpAccess:
		vm.SetterHit = setter
		return nil
	}
	vm.Reads.noteFault(key)
	return nil
}

// writeOwn replaces the value of id's own writable data property key.
func (vm *VM) writeOwn(id value.Id, key object.Atom, v value.Value) error {
	vm.markContained(v)
	o := &vm.Heap[id]
	switch k := o.Kind.(type) {
	case *object.KindArray:
		if i, ok := vm.Strings.Index(key); ok && int(i) < len(k.Items) {
			k.Items[i] = v
			return nil
		}
		if key == vm.Names.Length && o.Flags&object.FlagSparse == 0 {
			return vm.setArrayLength(id, v)
		}
	case *object.KindArguments:
		if i, ok := vm.Strings.Index(key); ok && int(i) < len(k.Items) {
			k.Items[i] = v
			return nil
		}
	}
	o.Props.Insert(key, v, object.FlagDefault)
	return nil
}

// addOwn creates key on the receiver, which must be an extensible object.
func (vm *VM) addOwn(receiver value.Value, key object.Atom, v value.Value) error {
	id, ok := receiver.AsObj()
	if !ok {
		text, _ := vm.ToString(receiver)
		return vm.typeErr("Cannot create property '%s' on %s '%s'", vm.KeyText(key), vm.TypeOfName(receiver), text)
	}
	if vm.Heap[id].Flags&object.FlagNonExtensible != 0 {
		return vm.typeErr("Cannot add property %s, object is not extensible", vm.KeyText(key))
	}
	vm.Define(id, key, v)
	return nil
}

// RejectCircular fails with a TypeError when storing v in container would
// make container reach itself.
func (vm *VM) RejectCircular(container value.Id, v value.Value, label string) error {
	start, ok := v.AsObj()
	if !ok || !vm.reaches(start, container) {
		return nil
	}
	return vm.typeErr("%s contains a circular value.", label)
}

// reaches reports whether target is reachable from start through data:
// array and arguments elements and data property values.
func (vm *VM) reaches(start, target value.Id) bool {
	seen := map[value.Id]bool{}
	pending := []value.Id{start}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if id == target {
			return true
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		o := &vm.Heap[id]
		switch k := o.Kind.(type) {
		case *object.KindArray:
			pending = appendObjects(pending, k.Items)
		case *object.KindArguments:
			pending = appendObjects(pending, k.Items)
		}
		for _, p := range o.Props.Items.Slice() {
			if p.Flags&object.FlagAccessor == 0 {
				pending = appendObjects(pending, []value.Value{p.Value()})
			}
		}
	}
	return false
}

// appendObjects appends the object ids among vs.
func appendObjects(ids []value.Id, vs []value.Value) []value.Id {
	for _, v := range vs {
		if id, ok := v.AsObj(); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// ---------------------------------------------------------------------------
// Conversions and comparisons
// ---------------------------------------------------------------------------

// SameValue is the SameValue comparison: NaN equals NaN, and +0 differs from -0.
func (vm *VM) SameValue(a, b value.Value) bool {
	if a.Kind == value.KindNum && b.Kind == value.KindNum {
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		return a.Num == b.Num && math.Signbit(a.Num) == math.Signbit(b.Num)
	}
	return vm.StrictEq(a, b)
}

// StrictEq is the === comparison.
func (vm *VM) StrictEq(a, b value.Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case value.KindUndef, value.KindNull, value.KindUninit:
		return true
	case value.KindBool:
		return a.Bool == b.Bool
	case value.KindNum:
		return a.Num == b.Num
	case value.KindStr:
		return a.Str == b.Str || vm.Text(a.Str) == vm.Text(b.Str)
	case value.KindObj:
		return a.Obj == b.Obj
	case value.KindSym:
		return a.Sym == b.Sym
	case value.KindBig:
		x, y := vm.BigIntVal(a.Big), vm.BigIntVal(b.Big)
		return x != nil && y != nil && x.Cmp(y) == 0
	}
	return false
}

// ToBool is ToBoolean.
func (vm *VM) ToBool(v value.Value) bool {
	switch v.Kind {
	case value.KindBool:
		return v.Bool
	case value.KindNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case value.KindStr:
		return vm.Text(v.Str) != ""
	case value.KindBig:
		n := vm.BigIntVal(v.Big)
		return n != nil && n.Sign() != 0
	case value.KindObj, value.KindSym:
		return true
	}
	return false
}

// ToString is ToString for the values this core holds; an object converts
// as Object.prototype.toString, Array.prototype.join, or Error.prototype.toString
// would without running program code.
func (vm *VM) ToString(v value.Value) (string, error) {
	return vm.toString(v, map[value.Id]bool{})
}

// toString converts v, with visiting guarding against cyclic arrays.
func (vm *VM) toString(v value.Value, visiting map[value.Id]bool) (string, error) {
	switch v.Kind {
	case value.KindUndef, value.KindUninit:
		return "undefined", nil
	case value.KindNull:
		return "null", nil
	case value.KindBool:
		return strconv.FormatBool(v.Bool), nil
	case value.KindNum:
		return value.NumToString(v.Num), nil
	case value.KindStr:
		return vm.Text(v.Str), nil
	case value.KindBig:
		if n := vm.BigIntVal(v.Big); n != nil {
			return n.String(), nil
		}
		return "0", nil
	case value.KindSym:
		return "", throwErr(vm.TypeError(symbolStringMessage))
	}
	return vm.objectString(v.Obj, visiting)
}

// objectString converts an object to its default string.
func (vm *VM) objectString(id value.Id, visiting map[value.Id]bool) (string, error) {
	switch k := vm.Heap[id].Kind.(type) {
	case *object.KindArray:
		if visiting[id] || len(visiting) >= vm.MaxValueDepth {
			return "", nil
		}
		visiting[id] = true
		defer delete(visiting, id)
		parts := make([]string, len(k.Items))
		for i, item := range k.Items {
			if item.IsNullish() || item.Kind == value.KindUninit {
				continue
			}
			s, err := vm.toString(item, visiting)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return strings.Join(parts, ","), nil
	case *object.KindError:
		name := vm.peekString(id, vm.Names.Name, "Error")
		msg := vm.peekString(id, vm.Names.Message, "")
		switch {
		case msg == "":
			return name, nil
		case name == "":
			return msg, nil
		}
		return name + ": " + msg, nil
	case *object.KindClosure, *object.KindNative, *object.KindBound:
		return "function " + vm.functionName(id) + "() { [native code] }", nil
	}
	return "[object Object]", nil
}

// peekString reads a string property for display, or fallback.
func (vm *VM) peekString(id value.Id, key object.Atom, fallback string) string {
	v := vm.Peek(id, key)
	if v.Kind == value.KindStr {
		return vm.Text(v.Str)
	}
	return fallback
}

// ToPropertyKey converts v to a property key.
func (vm *VM) ToPropertyKey(v value.Value) (object.Atom, error) {
	switch v.Kind {
	case value.KindSym:
		return v.Sym, nil
	case value.KindStr:
		return vm.Strings.Intern(vm.Text(v.Str)), nil
	}
	s, err := vm.ToString(v)
	if err != nil {
		return 0, err
	}
	return vm.Strings.Intern(s), nil
}

// TypeOfName returns the typeof of v.
func (vm *VM) TypeOfName(v value.Value) string {
	switch v.Kind {
	case value.KindNull:
		return "null"
	case value.KindBool:
		return "boolean"
	case value.KindNum:
		return "number"
	case value.KindStr:
		return "string"
	case value.KindSym:
		return "symbol"
	case value.KindBig:
		return "bigint"
	case value.KindObj:
		if vm.IsCallable(v) {
			return "function"
		}
		return "object"
	}
	return "undefined"
}

// DescribeValue describes v for an error message, as "an array" or "a number".
func (vm *VM) DescribeValue(v value.Value) string {
	switch v.Kind {
	case value.KindUndef, value.KindUninit:
		return "undefined"
	case value.KindNull:
		return "null"
	case value.KindObj:
	default:
		return "a " + vm.TypeOfName(v)
	}
	switch vm.Heap[v.Obj].Kind.(type) {
	case *object.KindArray:
		return "an array"
	case *object.KindNamespace:
		return "a namespace reference"
	case *object.KindClosure, *object.KindNative, *object.KindBound:
		return "a function"
	case *object.KindPromise:
		return "an un-awaited Promise"
	case *object.KindGenerator:
		return "a generator"
	case *object.KindArrayIter, *object.KindMapIter, *object.KindStrIter, *object.KindListIter:
		return "an iterator"
	case *object.KindMap:
		return "a Map"
	case *object.KindSet:
		return "a Set"
	case *object.KindDate:
		return "a Date"
	case *object.KindError:
		return "an Error"
	}
	return "a data object"
}

// ---------------------------------------------------------------------------
// Calls
// ---------------------------------------------------------------------------

// Call calls fn with an undefined this.
func (vm *VM) Call(fn value.Value, args []value.Value) Result {
	return vm.CallWithThis(fn, value.Undef(), args)
}

// CallWithThis calls fn with this and args, running it to completion.
func (vm *VM) CallWithThis(fn, this value.Value, args []value.Value) Result {
	id, ok := fn.AsObj()
	if !ok || !vm.Heap[id].IsCallable() {
		text, _ := vm.ToString(fn)
		if fn.Kind == value.KindObj || fn.Kind == value.KindSym {
			text = vm.DescribeValue(fn)
		}
		return ErrResult(vm.TypeError(text + " is not a function"))
	}
	if vm.callDepth >= MaxCallDepth {
		return ErrResult(vm.RangeError(callDepthMessage))
	}
	vm.callDepth++
	defer func() { vm.callDepth-- }()

	switch k := vm.Heap[id].Kind.(type) {
	case *object.KindNative:
		f, _ := k.F.(NativeFn)
		return vm.runNative(f, this, args, id)
	case *object.KindClosure:
		var f NativeFn
		if k.Closure != nil && k.Closure.Proto != nil {
			f, _ = k.Closure.Proto.Code.(NativeFn)
		}
		return vm.runNative(f, this, args, id)
	case *object.KindBound:
		all := make([]value.Value, 0, len(k.Args)+len(args))
		all = append(append(all, k.Args...), args...)
		return vm.CallWithThis(k.Target, k.This, all)
	}
	return ErrResult(vm.TypeError("a namespace reference is not callable without its host"))
}

// runNative runs a Go function body, failing it if it reached a program
// accessor it could not call. A fault left by the caller is kept for it.
func (vm *VM) runNative(f NativeFn, this value.Value, args []value.Value, callee value.Id) Result {
	if f == nil {
		return OkResult(value.Undef())
	}
	outer := vm.Reads.takeFault()
	r := vm.CheckedNative(f(vm, this, args, callee))
	vm.Reads.Fault, vm.Reads.HasFault = outer.Val, outer.Ok
	return r
}

// ---------------------------------------------------------------------------
// Native frames
// ---------------------------------------------------------------------------

// NativeOp is the family of native frames a frame belongs to.
type NativeOp uint8

// Native frame families.
const (
	// NativeOpCallbacks are frames that call program functions on a built-in's
	// behalf, such as accessor halves.
	NativeOpCallbacks NativeOp = iota
	// NativeOpSettle are frames that call a promise handler, a finally
	// cleanup, a thenable's then, an executor, or a Promise.try callback, and
	// settle a promise with how it ended (see SettleStep).
	NativeOpSettle
)

// InputKind is what a native frame's step is told.
type InputKind uint8

// Step inputs.
const (
	// InputStart starts the frame.
	InputStart InputKind = iota
	// InputReturned gives the result of the call the last step made.
	InputReturned
	// InputThrew gives what that call threw.
	InputThrew
	// InputFinished tells the frame it is being finished early.
	InputFinished
)

// Input is a native frame step's input.
type Input struct {
	Kind  InputKind
	Value value.Value
}

// StartInput is the first input of a frame.
func StartInput() Input { return Input{Kind: InputStart} }

// ReturnedInput gives a step the result of its call.
func ReturnedInput(v value.Value) Input { return Input{Kind: InputReturned, Value: v} }

// ThrewInput gives a step what its call threw.
func ThrewInput(e value.Value) Input { return Input{Kind: InputThrew, Value: e} }

// FinishedInput finishes a frame early with v.
func FinishedInput(v value.Value) Input { return Input{Kind: InputFinished, Value: v} }

// NativeStepKind is what a native frame's step asks for.
type NativeStepKind uint8

// Native step kinds.
const (
	// StepDone finishes the frame with a value.
	StepDone NativeStepKind = iota
	// StepDoneEmpty finishes the frame leaving no value.
	StepDoneEmpty
	// StepCall calls the callee on the stack, with its this and Argc arguments
	// above it; the result is the step's next input.
	StepCall
)

// NativeStep is a native frame step's outcome.
type NativeStep struct {
	Kind  NativeStepKind
	Value value.Value
	Argc  int
}

// DoneStep finishes a frame with v.
func DoneStep(v value.Value) NativeStep { return NativeStep{Kind: StepDone, Value: v} }

// DoneEmptyStep finishes a frame without a value.
func DoneEmptyStep() NativeStep { return NativeStep{Kind: StepDoneEmpty} }

// CallStep makes the call pushed on the stack with argc arguments.
func CallStep(argc int) NativeStep { return NativeStep{Kind: StepCall, Argc: argc} }

// StepFn runs one step of a native frame.
type StepFn func(vm *VM, fr Frame, in Input) (NativeStep, error)

// Frame is a native frame: its family, which frame of it, and its slots on
// the stack. Below its slots lie its callee and this.
type Frame struct {
	Op   NativeOp
	Sub  uint16
	base int
	size int
}

// activeFrame is a running frame and its next input.
type activeFrame struct {
	Frame
	pending Input
}

// Base returns the stack index of the frame's first slot.
func (fr Frame) Base() int { return fr.base }

// Size returns the number of the frame's slots.
func (fr Frame) Size() int { return fr.size }

// Get returns slot i's value.
func (fr Frame) Get(vm *VM, i int) value.Value { return vm.Stack[fr.base+i].Get() }

// Set stores v in slot i.
func (fr Frame) Set(vm *VM, i int, v value.Value) { vm.Stack[fr.base+i] = value.Pack(v) }

// Index returns slot i as a count or index.
func (fr Frame) Index(vm *VM, i int) int {
	v := fr.Get(vm, i)
	if v.Kind != value.KindNum {
		return 0
	}
	return int(v.Num)
}

// SetIndex stores a count or index in slot i.
func (fr Frame) SetIndex(vm *VM, i, n int) { vm.Stack[fr.base+i] = value.SlotIndex(n) }

// CallSlots pushes a call of callee with this and args, returning the step
// that makes it.
func (fr Frame) CallSlots(vm *VM, callee, this value.Value, args ...value.Value) (NativeStep, error) {
	vm.push(callee)
	vm.push(this)
	for _, a := range args {
		vm.push(a)
	}
	return CallStep(len(args)), nil
}

// push pushes v on the stack.
func (vm *VM) push(v value.Value) { vm.Stack = append(vm.Stack, value.Pack(v)) }

// FrameDepth returns the number of running native frames.
func (vm *VM) FrameDepth() int { return len(vm.frames) }

// stepFunc returns the step function of a frame family and member.
func stepFunc(op NativeOp, sub uint16) (StepFn, bool) {
	switch op {
	case NativeOpSettle:
		return SettleStep, sub == SubSettle
	case NativeOpCallbacks:
	default:
		return nil, false
	}
	switch sub {
	case SubGetterMethod:
		return GetterMethodStep, true
	case SubSetter:
		return SetterStep, true
	case SubSetterDrop:
		return SetterDropStep, true
	case SubCopy:
		return CopyStep, true
	case SubCross:
		return CrossFrameStep, true
	case SubHostWait:
		return WaitStep, true
	}
	return nil, false
}

// EnterNativeWith pushes callee, this, and slots, and runs a native frame
// over them until it finishes. As an instruction expects, the frame's value
// (for StepDone) replaces callee, this, and the slots on the stack, and is
// also returned.
func (vm *VM) EnterNativeWith(op NativeOp, sub uint16, callee, this value.Value, slots []value.Value) Result {
	if _, ok := stepFunc(op, sub); !ok {
		return ErrResult(vm.ErrorVal("Error", fmt.Sprintf("no native frame %d of family %d", sub, op)))
	}
	vm.push(callee)
	vm.push(this)
	base := len(vm.Stack)
	for _, s := range slots {
		vm.push(s)
	}
	stop := len(vm.frames)
	vm.frames = append(vm.frames, activeFrame{
		Frame:   Frame{Op: op, Sub: sub, base: base, size: len(slots)},
		pending: StartInput(),
	})
	return vm.RunFrames(stop)
}

// RunFrames steps native frames until only stop of them remain, making the
// calls they ask for, and returns the result of the last frame to finish.
func (vm *VM) RunFrames(stop int) Result {
	result := OkResult(value.Undef())
	for len(vm.frames) > stop {
		top := len(vm.frames) - 1
		rec := vm.frames[top]
		step, _ := stepFunc(rec.Op, rec.Sub)
		next, err := step(vm, rec.Frame, rec.pending)
		if err != nil {
			result = ErrResult(vm.ThrownValue(err))
			vm.exitFrame(top, nil)
			continue
		}
		switch next.Kind {
		case StepCall:
			r := vm.callFromStack(next.Argc)
			if r.Threw {
				vm.frames[top].pending = ThrewInput(r.Value)
			} else {
				vm.frames[top].pending = ReturnedInput(r.Value)
			}
		case StepDone:
			result = OkResult(next.Value)
			vm.exitFrame(top, &next.Value)
		case StepDoneEmpty:
			result = OkResult(value.Undef())
			vm.exitFrame(top, nil)
		}
	}
	return result
}

// exitFrame drops frame i, its callee, this, and slots, leaving v if given.
func (vm *VM) exitFrame(i int, v *value.Value) {
	vm.Stack = vm.Stack[:vm.frames[i].base-2]
	vm.frames = vm.frames[:i]
	if v != nil {
		vm.push(*v)
	}
}

// callFromStack pops a pushed call and makes it.
func (vm *VM) callFromStack(argc int) Result {
	n := len(vm.Stack)
	at := n - argc - 2
	callee, this := vm.Stack[at].Get(), vm.Stack[at+1].Get()
	args := make([]value.Value, argc)
	for i := range args {
		args[i] = vm.Stack[at+2+i].Get()
	}
	vm.Stack = vm.Stack[:at]
	return vm.CallWithThis(callee, this, args)
}

// ---------------------------------------------------------------------------
// Job queue
// ---------------------------------------------------------------------------

// EnqueueJob queues a job.
func (vm *VM) EnqueueJob(j Job) { vm.Jobs = append(vm.Jobs, j) }

// DrainJobs runs queued jobs in order with RunJob, including those they
// queue, until the queue is empty or a job throws; a throw is returned, with
// later jobs left queued.
func (vm *VM) DrainJobs() Result {
	for len(vm.Jobs) > 0 {
		j := vm.Jobs[0]
		vm.Jobs = vm.Jobs[1:]
		if r := vm.RunJob(j); r.Threw {
			return r
		}
	}
	return OkResult(value.Undef())
}
