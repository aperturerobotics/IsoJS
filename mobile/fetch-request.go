package mobile

// FetchRequest describes one HTTP exchange for a FetchTransport to execute.
type FetchRequest struct {
	// ID identifies the request, for cancellation.
	ID uint64
	// URL is the URL to fetch.
	URL string
	// Addresses lists the IP addresses to connect to, resolved and checked
	// beforehand.
	Addresses []string
	// Method is the HTTP method.
	Method string
	// Headers lists the request headers.
	Headers []HttpHeader
	// Body is the request body.
	Body []byte
	// TimeoutMs is how long the transport may take, in milliseconds.
	TimeoutMs uint64
	// MaxResponseBytes is the largest response body the transport may return.
	MaxResponseBytes uint64
}
