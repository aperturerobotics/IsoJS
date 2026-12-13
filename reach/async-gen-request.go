package reach

// AsyncGenRequest is a queued request on an async generator.
type AsyncGenRequest struct {
	Value   Value
	Promise Id
}
