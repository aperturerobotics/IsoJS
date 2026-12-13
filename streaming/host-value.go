package streaming

// HostValue is a host-side value exchanged with the program across streaming APIs.
type HostValue struct {
	// Kind selects which payload field is meaningful.
	Kind ValueKind
	// Bool is the payload of a boolean.
	Bool bool
	// Number is the payload of a number.
	Number float64
	// Str is the payload of a string.
	Str string
	// Bytes is the payload of a byte buffer.
	Bytes []byte
	// Array is the payload of an array.
	Array []HostValue
	// Object is the payload of an object.
	Object []ObjectField
	// Err is the payload of an error.
	Err *HostError
	// Func is the payload of a function.
	Func *HostFunction
	// Response is the payload of a streaming response.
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
