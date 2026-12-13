package sessions

// Obj is a heap-allocated JavaScript object.
type Obj struct {
	Proto     *ObjID
	Flags     uint16
	Kind      ObjKind
	Props     []Prop
	Items     []Value
	Closure   *ClosureData
	Native    *NativeData
	Bytes     *BytesData
	DateMs    float64
	RegExp    *RegExpData
	MapLive   int
	HostHooks [3]Value // [get, set, delete] for ObjHostItems
	Marked    bool
	Freed     bool
}

// PropFind returns a pointer to the own property matching key, or nil.
func (o *Obj) PropFind(key Atom) *Prop {
	for i := range o.Props {
		if o.Props[i].Key == key {
			return &o.Props[i]
		}
	}
	return nil
}
