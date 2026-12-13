package builtins

import (
	"regexp"
)

// Object is a heap-allocated JavaScript object.
type Object struct {
	ID            ObjectID
	Kind          ObjectKind
	Name          string
	Length        int
	Fn            NativeFn
	Fast          FastMath
	Proto         ObjectID
	Props         map[string]Value
	Hidden        map[string]Value
	Getters       map[string]func(vm *VM) (Value, error)
	Items         []Value
	RegExpPat     string
	RegExpFlag    string
	RegExp        *regexp.Regexp
	ToPrim        func(vm *VM, hint Hint) (Value, error)
	Callback      func(vm *VM, args []Value) (Value, error)
	UnsupportedFn bool
	IterItems     []Value
	IterIndex     int
}
