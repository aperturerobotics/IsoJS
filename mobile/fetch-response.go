package mobile

// FetchResponse is the raw response returned by a FetchTransport without following redirects.
type FetchResponse struct {
	Status        uint16
	Headers       []HttpHeader
	Body          []byte
	RemoteAddress *string
}
