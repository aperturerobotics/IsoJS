package mobile

// FetchResponse is the raw response returned by a FetchTransport without following redirects.
type FetchResponse struct {
	// Status is the HTTP status code.
	Status uint16
	// Headers lists the response headers.
	Headers []HttpHeader
	// Body is the response body.
	Body []byte
	// RemoteAddress is the address the response came from, or nil when unknown.
	RemoteAddress *string
}
