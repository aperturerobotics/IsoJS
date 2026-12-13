package core

// HostError is a named error under construction that becomes a KindError HostValue.
type HostError struct {
	// Kind is the error name.
	Kind string
	// Message is the error message.
	Message string
	// Fields lists extra properties set on the error.
	Fields []HostField
}

// WithField attaches an extra property to the error object and returns e.
func (e *HostError) WithField(key string, value HostValue) *HostError {
	e.Fields = append(e.Fields, HostField{Key: key, Value: value})
	return e
}
