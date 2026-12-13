package core

// StreamingResponse carries HTTP response metadata and an optional streaming body.
type StreamingResponse struct {
	// Status is the HTTP status code.
	Status uint16
	// StatusText is the HTTP status text.
	StatusText string
	// Redirected reports whether the response followed a redirect.
	Redirected bool
	// URL is the response URL.
	URL string
	// Headers lists the response headers.
	Headers []HeaderEntry
	// Body is the response body stream, or nil when there is none.
	Body HttpBody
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
