package reach

// AsyncGenRequest is a queued request on an async generator.
type AsyncGenRequest struct {
	// Value is the value the request passes to the generator.
	Value Value
	// Promise is the promise the request settles.
	Promise Id
}
