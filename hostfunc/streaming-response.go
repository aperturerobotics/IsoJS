package hostfunc

// StreamingResponse represents a host-streamed HTTP response crossing the boundary.
type StreamingResponse struct {
	Redirected bool
	Status     int
	StatusText string
	URL        string
}
