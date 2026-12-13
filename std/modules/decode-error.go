package modules

// DecodeError reports a corrupt or invalid precompiled module payload.
type DecodeError struct {
	// Message describes what is wrong with the payload.
	Message string
}

// Error implements the error interface.
func (e DecodeError) Error() string {
	return e.Message
}
