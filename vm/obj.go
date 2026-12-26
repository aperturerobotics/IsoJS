package vm

// Obj represents a heap-allocated object in the VM.
type Obj struct {
	// Proto is the prototype object's id, or NoID.
	Proto Id
	// Kind selects which payload the object carries.
	Kind ObjKind
	// Contained reports that the object was stored as an array element or data property.
	Contained bool
	// Flags holds host-level object flags such as FlagOpaque.
	Flags ObjFlags
	// Props is the object's own properties.
	Props PropTable

	// Items holds the elements of an array, or the primitive of an ObjWrapper.
	Items []Value
	// Payload is the one kind specific payload the object carries, such as
	// the *ClosureData of an ObjClosure, or nil. No object carries two, so
	// they share this field; read it through the typed accessors in
	// obj-payload.go, which return nil for an object of another kind.
	Payload any
}

// NewObj constructs an Obj with the given prototype and kind.
func NewObj(proto Id, kind ObjKind) Obj {
	return Obj{Proto: proto, Kind: kind}
}
