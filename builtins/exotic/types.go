package exotic

import (
	"github.com/aperturerobotics/isojs/builtins/core"
)

// Kind identifies the internal representation of a heap-allocated object.
type Kind uint8

const (
	// KindOrdinary is an ordinary object with no exotic behavior.
	KindOrdinary Kind = iota
	// KindRegExp is a RegExp.
	KindRegExp
	// KindBytes is a byte buffer or typed array.
	KindBytes
	// KindTextDecoder is a TextDecoder.
	KindTextDecoder
	// KindURL is a URL.
	KindURL
	// KindSearchParams is a URLSearchParams.
	KindSearchParams
	// KindMap is a Map.
	KindMap
	// KindSet is a Set.
	KindSet
	// KindDate is a Date.
	KindDate
	// KindWeakMap is a WeakMap.
	KindWeakMap
	// KindWeakSet is a WeakSet.
	KindWeakSet
	// KindHeaders is a Headers.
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
	// ValueUndefined is the undefined value.
	ValueUndefined ValueKind = iota
	// ValueNumber is a number held in Num.
	ValueNumber
	// ValueString is a string held in Str.
	ValueString
	// ValueObj is an object reference held in Obj.
	ValueObj
)

// Value represents a dynamically typed runtime value.
type Value struct {
	// Kind says which of the other fields holds the value.
	Kind ValueKind
	// Num holds the number when Kind is ValueNumber.
	Num float64
	// Str holds the string when Kind is ValueString.
	Str string
	// Obj holds the heap index when Kind is ValueObj.
	Obj ObjID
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

// RegExpHooks supplies RegExp-specific property and inspection behavior.
type RegExpHooks interface {
	// GetProp reads a RegExp accessor, reporting false when key is an ordinary
	// property.
	GetProp(vm *VM, id ObjID, key Atom) (Value, bool)
	// SetProp writes a RegExp accessor, reporting false when key is an ordinary
	// property.
	SetProp(vm *VM, id ObjID, key Atom, val Value) (bool, error)
	// Inspect returns the console representation of a RegExp.
	Inspect(vm *VM, id ObjID) string
}

// BytesHooks supplies byte-buffer, typed-array, and TextDecoder behavior.
type BytesHooks interface {
	// GetProp reads an indexed element or accessor of a byte buffer, reporting
	// false when key is an ordinary property.
	GetProp(vm *VM, id ObjID, key Atom) (Value, bool)
	// DecoderProp reads a TextDecoder accessor, reporting false when key is an
	// ordinary property.
	DecoderProp(vm *VM, id ObjID, key Atom) (Value, bool)
	// SetProp writes an indexed element or accessor, reporting false when key is
	// an ordinary property.
	SetProp(vm *VM, id ObjID, key Atom, val Value) (bool, error)
	// HasOwn reports whether key is an own indexed element.
	HasOwn(vm *VM, id ObjID, key Atom) bool
	// IndexLen returns the number of indexed elements.
	IndexLen(vm *VM, id ObjID) int
	// Inspect returns the console representation of the byte buffer.
	Inspect(vm *VM, id ObjID) string
	// JSONValue returns the value to serialize in place of the byte buffer, where
	// boundary is true when serialization crosses the host boundary.
	JSONValue(vm *VM, id ObjID, boundary bool) (Value, error)
}

// WebHooks supplies URL, URLSearchParams, and Headers behavior.
type WebHooks interface {
	// URLGet reads a URL accessor, reporting false when key is an ordinary
	// property.
	URLGet(vm *VM, id ObjID, key Atom) (Value, bool)
	// URLSet writes a URL accessor, reporting false when key is an ordinary
	// property.
	URLSet(vm *VM, id ObjID, key Atom, val Value) (bool, error)
	// URLHref returns the URL as a string.
	URLHref(vm *VM, id ObjID) string
	// ParamsSize returns the number of search parameters.
	ParamsSize(vm *VM, id ObjID) int
	// ParamsText returns the serialized search parameters.
	ParamsText(vm *VM, id ObjID) string
	// HeadersInspect returns the console representation of a Headers.
	HeadersInspect(vm *VM, id ObjID) string
	// HeadersObject returns the plain object a Headers serializes as.
	HeadersObject(vm *VM, id ObjID) Value
}

// DateHooks supplies Date formatting behavior.
type DateHooks interface {
	// Display returns the console representation of a Date with the given time
	// value.
	Display(millis float64) string
}
