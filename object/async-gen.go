package object

// AsyncGen is an async generator: its body, where it is, and the requests
// waiting for it.
type AsyncGen struct {
	State GenState
	Phase AsyncPhase
	Queue []AsyncRequest
}
