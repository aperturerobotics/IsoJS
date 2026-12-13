package streaming

import (
	"fmt"
)

// StreamingResponse is a live HTTP response whose body the host streams for as
// long as the program holds it. Shallow clones share the underlying stream handle.
type StreamingResponse struct {
	// ResponseType is the response type, such as basic or cors.
	ResponseType string
	// URL is the final URL of the response.
	URL string
	// Status is the HTTP status code.
	Status uint16
	// StatusText is the HTTP status text.
	StatusText string
	// Headers lists the response headers.
	Headers []Header
	// Redirected reports whether the response followed a redirect.
	Redirected bool
	body       *streamHandle
}

// WithType sets the response type and returns r for chaining.
func (r *StreamingResponse) WithType(responseType string) *StreamingResponse {
	r.ResponseType = responseType
	return r
}

// WithURL sets the response URL and returns r for chaining.
func (r *StreamingResponse) WithURL(url string) *StreamingResponse {
	r.URL = url
	return r
}

// WithStatusText sets the HTTP status text and returns r for chaining.
func (r *StreamingResponse) WithStatusText(text string) *StreamingResponse {
	r.StatusText = text
	return r
}

// WithHeader appends a header pair and returns r for chaining.
func (r *StreamingResponse) WithHeader(name, value string) *StreamingResponse {
	r.Headers = append(r.Headers, Header{Name: name, Value: value})
	return r
}

// WithRedirected sets the redirected flag and returns r for chaining.
func (r *StreamingResponse) WithRedirected(redirected bool) *StreamingResponse {
	r.Redirected = redirected
	return r
}

// Ok reports whether the HTTP status code is in the 2xx range [200, 299].
func (r *StreamingResponse) Ok() bool {
	return r.Status >= 200 && r.Status < 300
}

// HasBody reports whether the response has an attached body stream.
func (r *StreamingResponse) HasBody() bool {
	return r.body != nil
}

// Clone returns a copy of r's metadata sharing the same underlying body handle.
func (r *StreamingResponse) Clone() *StreamingResponse {
	// Copy headers slice so mutations on the copy do not alias the original.
	headers := make([]Header, len(r.Headers))
	copy(headers, r.Headers)
	return &StreamingResponse{
		ResponseType: r.ResponseType,
		URL:          r.URL,
		Status:       r.Status,
		StatusText:   r.StatusText,
		Headers:      headers,
		Redirected:   r.Redirected,
		body:         r.body,
	}
}

// String formats a concise debug representation of the response.
func (r *StreamingResponse) String() string {
	return fmt.Sprintf("StreamingResponse(%d %q)", r.Status, r.URL)
}
