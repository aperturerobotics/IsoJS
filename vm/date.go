package vm

// DateData is the payload of an ObjDate: its time value in milliseconds since
// the epoch, NaN for an invalid date, as psychoscript's Kind::Date(f64) holds.
type DateData struct {
	// Time is the time value; Date setters replace it in place.
	Time float64
}

// JSTag returns "Date" for Object.prototype.toString.
func (*DateData) JSTag() string { return "Date" }

// NewDate allocates a Date with time value t on Date.prototype.
func (v *Vm) NewDate(t float64) Value {
	o := NewObj(v.Realm.DateProto, ObjDate)
	o.SetData(&DateData{Time: t})
	return ObjValue(v.Alloc(o))
}

// DateOf returns the payload of val when it is a Date, or nil.
func (v *Vm) DateOf(val Value) *DateData {
	// A primitive is never a Date.
	if val.Kind != KindObj {
		return nil
	}

	// Only an ObjDate carries a DateData payload.
	obj := v.Heap.Get(val.Obj())
	if obj.Kind != ObjDate {
		return nil
	}
	d, _ := obj.Data().(*DateData)
	return d
}

// ThrowIncompatible throws psychoscript's TypeError for a built-in method
// called on a receiver of the wrong kind.
func (v *Vm) ThrowIncompatible(method string, this Value) error {
	return v.ThrowTypeError(method + " called on incompatible receiver " + v.DescribeValue(this) + ".")
}
