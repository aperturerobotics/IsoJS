package reach

// AsyncGenData holds an async generator's state and request queue.
type AsyncGenData struct {
	State GenState
	Queue []AsyncGenRequest
}
