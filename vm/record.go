package vm

// Field is one data property NewRecord defines.
type Field struct {
	// Key is the property's name.
	Key Atom
	// Val is the property's value.
	Val Value
}

// NewRecord allocates an ordinary object that defines fields in order, as
// NewObject followed by one DefineLiteral per field would: a repeated key
// keeps its first position and takes its last value. Its property list is
// sized for the fields once, and each field that follows the shared shape
// tree's first transition is written straight into its slot, so a run of
// records with the same keys pays one heap lookup per record rather than one
// per field. The object exists only after its values, which no program can
// observe: nothing references it until NewRecord returns.
func (v *Vm) NewRecord(fields []Field) Id {
	// Reserve the property slots, as pushLiteral does.
	id, obj := v.newObject(v.Realm.ObjectProto, ObjOrdinary)
	if n := len(fields); n > cap(obj.Props.List) {
		obj.Props.List = v.Heap.literalProps(n)
	}

	// Take defineLiteral's direct path inline while it applies: a fresh
	// object is ordinary and extensible, and stays unindexed below
	// propIndexMin. Any other field defines through defineLiteral, which
	// may add a shape, so the table is read again after it.
	shapes := v.Heap.shapes
	for i := range fields {
		f := &fields[i]
		from, n := obj.Props.Shape, len(obj.Props.List)
		if int(from) < len(shapes) && shapes[from].nextKey == f.Key && int(shapes[from].keys) == n &&
			n < cap(obj.Props.List) && n < propIndexMin && obj.Props.index == nil {
			// Reslicing the field over itself stores no pointer, so the
			// write pays no garbage collector barrier. The value moves by
			// words (see copyWords): the parser stored it field by field.
			v.markContained(f.Val)
			obj.Props.List = obj.Props.List[:n+1]
			p := &obj.Props.List[n]
			copyWords(&p.Value, &f.Val)
			p.Key, p.Flags, p.acc = f.Key, PropDefault, 0
			obj.Props.Shape = shapes[from].next
			continue
		}
		v.defineLiteral(id, f.Key, &f.Val)
		shapes = v.Heap.shapes
	}
	return id
}
