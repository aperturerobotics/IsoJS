package builtins

import (
	"regexp"
)

// Object is a heap-allocated JavaScript object.
type Object struct {
	// ID is the index of the object in VM.Heap.
	ID ObjectID
	// Kind selects how the object's other fields are used.
	Kind ObjectKind
	// Name is the name of a function object.
	Name string
	// Length is the length property of a function object.
	Length int
	// Fn is the native implementation of a function object.
	Fn NativeFn
	// Fast tags a built-in method that has an inline fast path.
	Fast FastMath
	// Proto is the id of the prototype object.
	Proto ObjectID
	// Props holds the enumerable own properties.
	Props map[string]Value
	// Hidden holds the own properties that are not enumerable.
	Hidden map[string]Value
	// Getters holds computed properties, which are read through their function.
	Getters map[string]func(vm *VM) (Value, error)
	// Items holds the elements of an array.
	Items []Value
	// RegExpPat is the source text of a RegExp.
	RegExpPat string
	// RegExpFlag is the flags of a RegExp.
	RegExpFlag string
	// RegExp is the compiled form of a RegExp.
	RegExp *regexp.Regexp
	// ToPrim is the custom ToPrimitive conversion, when the object has one.
	ToPrim func(vm *VM, hint Hint) (Value, error)
	// Callback is a Go function that invokes the object directly as a callback.
	Callback func(vm *VM, args []Value) (Value, error)
	// UnsupportedFn marks a function that callbacks cannot run.
	UnsupportedFn bool
	// IterItems holds the items an iterator walks.
	IterItems []Value
	// IterIndex is the position of the next item an iterator returns.
	IterIndex int
}
