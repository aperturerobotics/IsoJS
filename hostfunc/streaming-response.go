package hostfunc

// StreamingResponse represents a host-streamed HTTP response crossing the boundary.
type StreamingResponse struct {
	// Redirected reports whether the response followed a redirect.
	Redirected bool
	// Status is the HTTP status code.
	Status int
	// StatusText is the HTTP status text.
	StatusText string
	// URL is the final URL of the response.
	URL string
}
