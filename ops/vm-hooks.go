package ops

// VMHooks connect the operations to behaviour implemented elsewhere. Every
// hook is optional; a nil hook falls back to a plain default.
type VMHooks struct {
	// CallClosure runs a program closure.
	CallClosure func(vm *VM, fn, this Value, args []Value) (Value, error)
	// AccessorRead reads a built-in accessor not yet materialised on id.
	AccessorRead func(vm *VM, id ID, key Atom) (Value, error)
	// CollectGen drains a suspended generator into a slice.
	CollectGen func(vm *VM, id ID) ([]Value, error)
	// ResumeGenerator resumes generator id with a request (0 next, 1 return,
	// 2 throw), returning the produced value and whether the generator is done.
	ResumeGenerator func(vm *VM, id ID, mode uint8, received Value) (Value, bool, error)
	// ExoticGet reads key from exotic object id.
	ExoticGet func(vm *VM, id ID, key Atom) (Value, bool)
	// ExoticSet writes key on exotic object id, reporting whether it handled it.
	ExoticSet func(vm *VM, id ID, key Atom, val Value) (bool, error)
	// ExoticDelete deletes key from exotic object id.
	ExoticDelete func(vm *VM, id ID, key Atom) (handled, ok bool, err error)
	// ExoticHasOwn reports whether exotic object id has own key.
	ExoticHasOwn func(vm *VM, id ID, key Atom) bool
	// NamespaceNames lists the members of namespace path id.
	NamespaceNames func(vm *VM, id ID) ([]Atom, error)
	// ResolvePromise fulfils promise id with val.
	ResolvePromise func(vm *VM, id ID, val Value)
	// RejectPromise rejects promise id with reason.
	RejectPromise func(vm *VM, id ID, reason Value)
}
