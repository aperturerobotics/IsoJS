package core

// Accessors declares getter-only accessor slots on proto using Uninit sentinels
// so direct reads on the prototype or non-matching receivers route to AccessorRead.
func Accessors(vm *VM, proto ID, names []string) {
	for _, name := range names {
		k := vm.Atoms.InternStatic(name)
		vm.Heap.Get(proto).Props.Insert(k, UninitValue(), FixedFlags)
	}
}

// AccessorRead handles a built-in accessor read that the receiver's kind did not answer directly.
func AccessorRead(vm *VM, this ID, key Atom) (Value, error) {
	// Allow RegExp.prototype to answer its own accessors and handle Symbol.prototype.description.
	if !vm.RestrictedHit {
		if v, ok := PrototypeRead(vm, this, key); ok {
			return v, nil
		}
		if vm.SymbolAccessor(this, key) {
			return UndefValue(), &ThrownError{
				Value: vm.Hooks.ObjectThisSymbolError(vm, ObjValue(this), "description"),
			}
		}
	}
	return UndefValue(), &ThrownError{Value: AccessorError(vm, this, key)}
}

// PrototypeRead answers built-in accessor reads performed directly on a prototype
// that supports them (specifically RegExp.prototype).
func PrototypeRead(vm *VM, this ID, key Atom) (Value, bool) {
	if vm.Realm.Std.Loaded&LazyRegExp != 0 && this == vm.Realm.Std.RegExp {
		return vm.Hooks.RegExpPrototypeProp(vm, key)
	}
	return UndefValue(), false
}

// AccessorError builds the incompatible-receiver error for a misplaced accessor read.
func AccessorError(vm *VM, this ID, key Atom) Value {
	// Report restricted property access (e.g. caller/arguments) when flagged.
	if vm.RestrictedHit {
		vm.RestrictedHit = false
		return vm.Hooks.ObjectRestrictedError(vm)
	}

	// Walk the prototype chain to locate the prototype that declared the accessor slot.
	owner := findAccessorOwner(vm, this, key)
	ctorName := resolveOwnerCtorName(vm, owner)
	keyText := vm.Atoms.Text(key)
	return Incompatible(vm, ctorName+".prototype."+keyText, ObjValue(this))
}

func findAccessorOwner(vm *VM, start ID, key Atom) *ID {
	cur := &start
	for cur != nil {
		obj := vm.Heap.Get(*cur)
		if v, ok := obj.Props.Get(key); ok && v.Kind == KindUninit {
			return cur
		}
		cur = obj.Proto
	}
	return nil
}

func resolveOwnerCtorName(vm *VM, owner *ID) string {
	// Read owner.constructor.name when both links are present and string-typed.
	if owner == nil {
		return ""
	}
	ctorVal := vm.GetObj(*owner, vm.Names.Constructor)
	if ctorVal.Kind != KindObj {
		return ""
	}
	nameVal := vm.GetObj(ctorVal.ObjID, vm.Names.Name)
	if nameVal.Kind != KindStr {
		return ""
	}
	return vm.Text(nameVal.Str)
}
