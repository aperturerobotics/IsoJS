package vm

// AsyncGenRequest represents a queued next/throw/return request on an async generator.
type AsyncGenRequest struct {
	// Kind is the request kind, one of ReqNext, ReqThrow, and ReqReturn.
	Kind uint8
	// Value is the value the request carries.
	Value Value
	// Promise is the promise the request settles with its result, or NoID
	// for one stepDirect made, answered in AsyncGenState.Answer.
	Promise Id
}
