package core

// Returned represents either an immediate host call result or an asynchronous one.
type Returned struct {
	Immediate bool
	Value     HostValue
	Err       error
	Pending   <-chan AsyncResult
}

// Await blocks until the Returned result is ready and returns its value or error.
func (r Returned) Await() (HostValue, error) {
	if r.Immediate {
		return r.Value, r.Err
	}
	res := <-r.Pending
	return res.Value, res.Err
}
