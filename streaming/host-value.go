package streaming

// HostValue is a host-side value exchanged with the program across streaming APIs.
type HostValue struct {
	Kind     ValueKind
	Bool     bool
	Number   float64
	Str      string
	Bytes    []byte
	Array    []HostValue
	Object   []ObjectField
	Err      *HostError
	Func     *HostFunction
	Response *StreamingResponse
}

// Field looks up a property by key on an object HostValue.
func (v HostValue) Field(key string) (HostValue, bool) {
	if v.Kind != KindObject {
		return UndefinedValue(), false
	}
	for _, f := range v.Object {
		if f.Key == key {
			return f.Value, true
		}
	}
	return UndefinedValue(), false
}
