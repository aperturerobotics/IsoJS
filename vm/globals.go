package vm

// readGlobal returns the value of global slot i: globalThis's own property of
// the slot's name when the VM has a globalThis that holds one, and otherwise
// the slot, which is uninitialized for an unbound name. A getter may throw.
func (v *Vm) readGlobal(i int) (Value, error) {
	if v.GlobalObj != NoID && i < len(v.GlobalNames) {
		if p := v.globalProp(i); p != nil {
			return p.Value, nil
		}
		if key := v.GlobalNames[i]; v.HasOwn(v.GlobalObj, key) {
			return v.Get(v.GlobalObj, key)
		}
	}
	return v.Globals[i], nil
}

// globalProp returns globalThis's own data property of global slot i's name,
// or nil when it has none or a read of it runs code. It remembers where each
// slot's property was, so a repeated read costs one key compare: a key is in
// a table once, so a remembered place that still holds it is right however
// the table changed since.
func (v *Vm) globalProp(i int) *Prop {
	// Try the remembered place.
	if i >= len(v.GlobalNames) {
		return nil
	}
	key, props := v.GlobalNames[i], &v.Heap.Get(v.GlobalObj).Props
	if i >= len(v.globalAt) {
		v.globalAt = append(v.globalAt, make([]int32, len(v.GlobalNames)-len(v.globalAt))...)
	}
	at := int(v.globalAt[i])

	// Look the key up when the place holds another one.
	if at >= len(props.List) || props.List[at].Key != key {
		if at = props.Find(key); at < 0 {
			return nil
		}
		v.globalAt[i] = int32(at)
	}
	if p := &props.List[at]; isCachableData(p) {
		return p
	}
	return nil
}
