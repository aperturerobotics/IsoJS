package reach

// AsyncGenData holds an async generator's state and request queue.
type AsyncGenData struct {
	// State is the generator's lifecycle state and its saved frame.
	State GenState
	// Queue is the requests waiting to resume the generator, oldest first.
	Queue []AsyncGenRequest
}
