package host

// PropEntry is one own property of an object.
type PropEntry struct {
	Key      Atom
	Value    Value
	Flags    PropFlags
	Accessor *Accessor
}
