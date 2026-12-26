package vm

// namespace.go is the program's side of a host namespace, as psychoscript
// 0.9.0 keeps it: a namespace global is a root reference, and reading any
// string key of a reference makes a new reference one level down, whether or
// not the host has anything there. A call through a reference asks the host
// (RunHost.OnNamespace) for the function at its path; listing its keys asks
// the host too (RunHost.NamespaceKeys). A reference holds no properties and
// has no prototype.

// nsMember reads key of namespace reference id: a symbol reads as
// undefined, and any other key is the path one level down.
func (v *Vm) nsMember(id Id, key Atom) Value {
	if IsSymbolAtom(key) {
		return UndefValue()
	}
	return v.NsRef(NsPath{Name: key, Parent: id})
}

// NsPathOf returns namespace reference id's root name and the keys from the
// root down to it.
func (v *Vm) NsPathOf(id Id) (root Atom, keys []Atom) {
	// Walk up to the root, then put the keys in order.
	for {
		p := v.Heap.Get(id).Ns()
		if p == nil {
			break
		}
		if p.Root {
			root = p.Name
			break
		}
		keys = append(keys, p.Name)
		id = p.Parent
	}
	for i, j := 0, len(keys)-1; i < j; i, j = i+1, j-1 {
		keys[i], keys[j] = keys[j], keys[i]
	}
	return root, keys
}

// IsNamespace reports whether val is a namespace reference.
func (v *Vm) IsNamespace(val Value) bool {
	return val.Kind == KindObj && v.Heap.Get(val.Obj()).Kind == ObjNamespace
}

// NamespaceRoot is the global namespace reference id is under, which names
// it in messages.
func (v *Vm) NamespaceRoot(id Id) string {
	var root Atom
	for {
		p := v.Heap.Get(id).Ns()
		if p == nil {
			break
		}
		if p.Root {
			root = p.Name
			break
		}
		id = p.Parent
	}
	return v.Atoms.Text(root)
}

// NamespaceNames lists the names under reference id's path, as strings, or
// the value listing them threw.
func (v *Vm) NamespaceNames(id Id) ([]Value, *Value) {
	// Ask the host, then make each name a string.
	if v.Host.NamespaceKeys == nil {
		return nil, nil
	}
	keys, err := v.Host.NamespaceKeys(v, id)
	if err != nil {
		e := v.ErrorValue(err)
		return nil, &e
	}
	out := make([]Value, len(keys))
	for i, k := range keys {
		out[i] = v.StrVal(k)
	}
	return out, nil
}

// NamespaceNotData is the failure for reading reference id's members as
// data where label reads them, as psychoscript's enumerable_source.
func (v *Vm) NamespaceNotData(label string, id Id) Value {
	root := v.NamespaceRoot(id)
	return v.InvalidData(label + " cannot read " + root + ": it is a namespace of host functions, not plain data. Use Object.keys(" + root + ") for its names.")
}

// namespaceKeyError is the TypeError for reading or writing reference id
// with a key that is not a string, at the member's key.
func (v *Vm) namespaceKeyError(id Id) Value {
	return v.atSite(v.TypeError(v.NamespaceRoot(id)+" paths must use string property names."), SiteKey)
}
