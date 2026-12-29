package vm

// AsyncPhase is where an async generator's body stands between requests, as
// psychoscript's AsyncPhase tracks it.
type AsyncPhase uint8

const (
	// AsyncStart is a generator whose body has not run.
	AsyncStart AsyncPhase = iota
	// AsyncYield is a body paused at a yield, waiting for a request.
	AsyncYield
	// AsyncExecuting is a body running or awaiting; requests queue.
	AsyncExecuting
	// AsyncAwaitingReturn is a finished generator settling a return(value)
	// once value does.
	AsyncAwaitingReturn
	// AsyncCompleted is a finished generator.
	AsyncCompleted
)

// AsyncGenState holds the execution state and request queue of an async
// generator. Queue holds the unanswered requests, oldest first; the oldest is
// the one the body is answering.
type AsyncGenState struct {
	// State is the suspended frame and execution state of the body.
	State GenState
	// Phase is where the body stands between requests.
	Phase AsyncPhase
	// Queue holds the unanswered requests, oldest first.
	Queue []AsyncGenRequest
	// Answer holds the answer to a request queued without a promise, from
	// the body's run until stepDirect, which made it, takes it.
	Answer AsyncAnswer
	// inlineQueue backs Queue for single-request async generators without a
	// separate slice allocation.
	inlineQueue [1]AsyncGenRequest
}
