package vm

// AsyncGenState holds the execution state and request queue of an async generator.
type AsyncGenState struct {
	State GenState
	Queue []AsyncGenRequest
}
