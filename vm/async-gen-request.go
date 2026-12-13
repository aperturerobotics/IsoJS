package vm

// AsyncGenRequest represents a queued next/throw/return request on an async generator.
type AsyncGenRequest struct {
	Kind    uint8
	Value   Value
	Promise Id
}
