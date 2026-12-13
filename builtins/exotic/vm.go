package exotic

import (
	"fmt"
)

// VM holds the heap, interned atoms, realm state, and subsystem hooks needed
// by exotic object operations.
type VM struct {
	// Heap holds every allocated object, indexed by ObjID.
	Heap []Object
	// Atoms interns property names.
	Atoms *AtomTable
	// Names caches the atoms of well-known property names.
	Names WellKnownNames
	// Realm holds the per-realm standard-library state.
	Realm Realm
	// Hooks holds the subsystem delegates.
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
