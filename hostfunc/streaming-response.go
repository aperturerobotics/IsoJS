package hostfunc

import (
	"fmt"
	"slices"
)

// StreamingResponse is a live HTTP response whose body the host streams for
// as long as the program holds it. Clones share the body.
type StreamingResponse struct {
	// ResponseType is the program's type: "default" unless set.
	ResponseType string
	// URL is the final URL of the response.
	URL string
	// Status is the HTTP status code.
	Status uint16
	// StatusText is the HTTP status text.
	StatusText string
	// Headers lists the header pairs; the program sees them as a Headers
	// object makes them, names lowercased.
	Headers []NameValue
	// Redirected reports whether the response followed a redirect.
	Redirected bool
	// body is the stream of the body, or nil for a response without one.
	body *stream
}

// NewStreamingResponse makes a response with status and body; a nil body
// is a response without one, such as a 204.
func NewStreamingResponse(status uint16, body HttpBody) *StreamingResponse {
	r := &StreamingResponse{ResponseType: "default", Status: status}
	if body != nil {
		r.body = newStream(sourceOf(body))
	}
	return r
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
	r.Headers = append(r.Headers, NameValue{Name: name, Value: value})
	return r
}

// WithRedirected sets the redirected flag and returns r for chaining.
func (r *StreamingResponse) WithRedirected(redirected bool) *StreamingResponse {
	r.Redirected = redirected
	return r
}

// Ok reports whether the HTTP status code is in the 2xx range.
func (r *StreamingResponse) Ok() bool {
	return r.Status >= 200 && r.Status < 300
}

// HasBody reports whether the response has a body.
func (r *StreamingResponse) HasBody() bool {
	return r.body != nil
}

// Clone returns a copy of r's fields sharing its body.
func (r *StreamingResponse) Clone() *StreamingResponse {
	cp := *r
	cp.Headers = slices.Clone(r.Headers)
	return &cp
}

// String formats a concise debug representation of the response.
func (r *StreamingResponse) String() string {
	return fmt.Sprintf("StreamingResponse(%d %q)", r.Status, r.URL)
}
