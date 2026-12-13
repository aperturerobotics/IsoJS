package core

// StreamingResponse carries HTTP response metadata and an optional streaming body.
type StreamingResponse struct {
	Status     uint16
	StatusText string
	Redirected bool
	URL        string
	Headers    []HeaderEntry
	Body       HttpBody
}

// NewStreamingResponse creates a StreamingResponse with the given status and optional body.
func NewStreamingResponse(status uint16, body HttpBody) *StreamingResponse {
	return &StreamingResponse{
		Status: status,
		Body:   body,
	}
}

// HasBody reports whether the response has a body stream.
func (r *StreamingResponse) HasBody() bool {
	return r.Body != nil
}
