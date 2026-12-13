package object

// AsyncGen is an async generator: its body, where it is, and the requests
// waiting for it.
type AsyncGen struct {
	// State is the generator state and its saved frame.
	State GenState
	// Phase is where the generator is in its life.
	Phase AsyncPhase
	// Queue holds the requests waiting for the generator, oldest first.
	Queue []AsyncRequest
}
