package mobile

// FetchRequest describes one HTTP exchange for a FetchTransport to execute.
type FetchRequest struct {
	ID               uint64
	URL              string
	Addresses        []string
	Method           string
	Headers          []HttpHeader
	Body             []byte
	TimeoutMs        uint64
	MaxResponseBytes uint64
}
