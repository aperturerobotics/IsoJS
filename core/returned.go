package core

// Returned represents either an immediate host call result or an asynchronous one.
type Returned struct {
	// Immediate reports whether Value and Err hold the result.
	Immediate bool
	// Value is the result of an immediate call.
	Value HostValue
	// Err is the error of an immediate call.
	Err error
	// Pending delivers the result of an asynchronous call.
	Pending <-chan AsyncResult
}

// Await blocks until the Returned result is ready and returns its value or error.
func (r Returned) Await() (HostValue, error) {
	if r.Immediate {
		return r.Value, r.Err
	}
	res := <-r.Pending
	return res.Value, res.Err
}
