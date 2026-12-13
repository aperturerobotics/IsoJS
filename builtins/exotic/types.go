package exotic

import (
	"fmt"

	"github.com/aperturerobotics/isojs/builtins/core"
)

// Kind identifies the internal representation of a heap-allocated object.
type Kind uint8

const (
	KindOrdinary Kind = iota
	KindRegExp
	KindBytes
	KindTextDecoder
	KindURL
	KindSearchParams
	KindMap
	KindSet
	KindDate
	KindWeakMap
	KindWeakSet
	KindHeaders
)

// LazyGroup is a bitmask tracking which optional standard-library groups
// have been installed into a realm.
type LazyGroup uint32

const (
	// LazyBytes marks installation of byte-buffer and TextDecoder built-ins.
	LazyBytes LazyGroup = LazyGroup(core.LazyBytes)
	// LazyTyped marks installation of typed-array built-ins.
	LazyTyped LazyGroup = LazyGroup(core.LazyTyped)
	// LazyWeb marks installation of URL, URLSearchParams, and Headers built-ins.
	LazyWeb LazyGroup = LazyGroup(core.LazyWeb)
	// LazyRegExp marks installation of RegExp built-ins (no special JSON form).
	LazyRegExp LazyGroup = LazyGroup(core.LazyRegExp)
)

// Atom is an interned property-name identifier.
type Atom uint32

// ObjID indexes an object in VM.Heap.
type ObjID uint32

// ValueKind discriminates runtime values stored in Value.
type ValueKind uint8

const (
	ValueUndefined ValueKind = iota
	ValueNumber
	ValueString
	ValueObj
)

// Value represents a dynamically typed runtime value.
type Value struct {
	Kind ValueKind
	Num  float64
	Str  string
	Obj  ObjID
}

// NumberValue constructs a numeric Value.
func NumberValue(n float64) Value {
	return Value{Kind: ValueNumber, Num: n}
}

// StringValue constructs a string Value.
func StringValue(s string) Value {
	return Value{Kind: ValueString, Str: s}
}

// ObjValue constructs an object-reference Value.
func ObjValue(id ObjID) Value {
	return Value{Kind: ValueObj, Obj: id}
}

// IsObj reports whether v holds a heap object reference.
func (v Value) IsObj() bool {
	return v.Kind == ValueObj
}

// Exception represents a thrown runtime error value.
type Exception struct {
	Name    string
	Message string
	Target  Value
	Key     Atom
}

// Error implements the error interface.
func (e *Exception) Error() string {
	return fmt.Sprintf("%s: %s", e.Name, e.Message)
}

// AtomTable maps interned Atom IDs to their string text.
type AtomTable struct {
	entries []string
	index   map[string]Atom
}

// NewAtomTable creates an empty AtomTable.
func NewAtomTable() *AtomTable {
	return &AtomTable{
		index: make(map[string]Atom),
	}
}

// Intern returns the Atom for s, assigning a new ID if not yet present.
func (t *AtomTable) Intern(s string) Atom {
	// Return the existing atom when the string has already been interned.
	if id, ok := t.index[s]; ok {
		return id
	}

	// Allocate and index a new atom ID for unseen strings.
	id := Atom(len(t.entries))
	t.entries = append(t.entries, s)
	t.index[s] = id
	return id
}

// Text returns the string associated with id.
func (t *AtomTable) Text(id Atom) string {
	return t.entries[id]
}

// WellKnownNames caches frequently accessed property atoms.
type WellKnownNames struct {
	Size Atom
}

// StdState tracks lazy standard-library initialization flags for a realm.
type StdState struct {
	Loaded LazyGroup
}

// Realm holds per-realm standard-library state.
type Realm struct {
	Std StdState
}

// Object is a heap-allocated object header.
type Object struct {
	Kind       Kind
	DateMillis float64
}

// RegExpHooks supplies RegExp-specific property and inspection behavior.
type RegExpHooks interface {
	GetProp(vm *VM, id ObjID, key Atom) (Value, bool)
	SetProp(vm *VM, id ObjID, key Atom, val Value) (bool, error)
	Inspect(vm *VM, id ObjID) string
}

// BytesHooks supplies byte-buffer, typed-array, and TextDecoder behavior.
type BytesHooks interface {
	GetProp(vm *VM, id ObjID, key Atom) (Value, bool)
	DecoderProp(vm *VM, id ObjID, key Atom) (Value, bool)
	SetProp(vm *VM, id ObjID, key Atom, val Value) (bool, error)
	HasOwn(vm *VM, id ObjID, key Atom) bool
	IndexLen(vm *VM, id ObjID) int
	Inspect(vm *VM, id ObjID) string
	JSONValue(vm *VM, id ObjID, boundary bool) (Value, error)
}

// WebHooks supplies URL, URLSearchParams, and Headers behavior.
type WebHooks interface {
	URLGet(vm *VM, id ObjID, key Atom) (Value, bool)
	URLSet(vm *VM, id ObjID, key Atom, val Value) (bool, error)
	URLHref(vm *VM, id ObjID) string
	ParamsSize(vm *VM, id ObjID) int
	ParamsText(vm *VM, id ObjID) string
	HeadersInspect(vm *VM, id ObjID) string
	HeadersObject(vm *VM, id ObjID) Value
}

// DateHooks supplies Date formatting behavior.
type DateHooks interface {
	Display(millis float64) string
}

// Hooks groups the subsystem delegates invoked by exotic object operations.
type Hooks struct {
	RegExp RegExpHooks
	Bytes  BytesHooks
	Web    WebHooks
	Date   DateHooks
}

// VM holds the heap, interned atoms, realm state, and subsystem hooks needed
// by exotic object operations.
type VM struct {
	Heap  []Object
	Atoms *AtomTable
	Names WellKnownNames
	Realm Realm
	Hooks Hooks
}

// NewVM creates a VM with an initialized atom table and well-known property names.
func NewVM(hooks Hooks) *VM {
	atoms := NewAtomTable()
	sizeAtom := atoms.Intern("size")
	return &VM{
		Atoms: atoms,
		Names: WellKnownNames{Size: sizeAtom},
		Hooks: hooks,
	}
}

// AllocObject appends obj to the VM heap and returns its ObjID.
func (vm *VM) AllocObject(obj Object) ObjID {
	id := ObjID(len(vm.Heap))
	vm.Heap = append(vm.Heap, obj)
	return id
}

// StringVal wraps s as a runtime string Value.
func (vm *VM) StringVal(s string) Value {
	return StringValue(s)
}

// TypeError constructs a TypeError exception with the given message.
func (vm *VM) TypeError(msg string) error {
	return &Exception{
		Name:    "TypeError",
		Message: msg,
	}
}

// OnlyGetter constructs a TypeError for writing to a getter-only property.
func (vm *VM) OnlyGetter(target Value, key Atom) error {
	return &Exception{
		Name:    "TypeError",
		Message: fmt.Sprintf("Cannot set property %s which has only a getter.", vm.Atoms.Text(key)),
		Target:  target,
		Key:     key,
	}
}
