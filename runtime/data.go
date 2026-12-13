package runtime

// Data is JSON-like host data that preserves unpaired surrogates and supports
// iterative deep cloning without stack overflow on deeply nested values.
type Data struct {
	// Kind selects which payload field is meaningful.
	Kind DataKind
	// Bool is the payload of a boolean.
	Bool bool
	// Num is the payload of a number.
	Num float64
	// Str is the payload of a string.
	Str HostString
	// Array is the payload of an array.
	Array []Data
	// Object is the payload of an object.
	Object []DataEntry
}

// Copy returns a deep copy of d using an explicit stack (no recursion).
func (d Data) Copy() Data {
	// Clone arbitrarily deep arrays/objects iteratively to avoid stack overflow.
	type frame struct {
		src Data
		dst *Data
	}
	var root Data
	stack := []frame{{src: d, dst: &root}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch top.src.Kind {
		case DataArray:
			arr := make([]Data, len(top.src.Array))
			*top.dst = Data{Kind: DataArray, Array: arr}
			for i := len(top.src.Array) - 1; i >= 0; i-- {
				stack = append(stack, frame{src: top.src.Array[i], dst: &arr[i]})
			}
		case DataObject:
			entries := make([]DataEntry, len(top.src.Object))
			*top.dst = Data{Kind: DataObject, Object: entries}
			for i := len(top.src.Object) - 1; i >= 0; i-- {
				entries[i].Key = NewHostStringUTF16(top.src.Object[i].Key.units)
				stack = append(stack, frame{src: top.src.Object[i].Value, dst: &entries[i].Value})
			}
		case DataString:
			*top.dst = Data{Kind: DataString, Str: NewHostStringUTF16(top.src.Str.units)}
		default:
			*top.dst = top.src
		}
	}
	return root
}

// ToJSON converts Data into standard Go JSON-compatible values (nil, bool,
// float64, string, []any, map[string]any), replacing unpaired surrogates with U+FFFD.
func (d Data) ToJSON() any {
	switch d.Kind {
	case DataNull:
		return nil
	case DataBool:
		return d.Bool
	case DataNumber:
		return d.Num
	case DataString:
		return d.Str.ToStringLossy()
	case DataFunctionMarker:
		return "[Function]"
	case DataArray:
		out := make([]any, len(d.Array))
		for i, item := range d.Array {
			out[i] = item.ToJSON()
		}
		return out
	case DataObject:
		out := make(map[string]any, len(d.Object))
		for _, entry := range d.Object {
			out[entry.Key.ToStringLossy()] = entry.Value.ToJSON()
		}
		return out
	default:
		return nil
	}
}
