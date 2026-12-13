package core

import "bytes"

// Data wraps a program completion value returned from execution.
type Data struct {
	// Value is the completion value.
	Value HostValue
}

// ToJSONString serializes the completion value as JSON, mapping undefined to "null".
func (d Data) ToJSONString() string {
	var buf bytes.Buffer
	writeJSONValue(&buf, d.Value)
	return buf.String()
}
