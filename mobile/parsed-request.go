package mobile

import (
	"net/url"
)

// ParsedRequest is a guest fetch request validated for shape, method, headers, and body size.
type ParsedRequest struct {
	URL     *url.URL
	Method  string
	Headers []HttpHeader
	Body    []byte
}
