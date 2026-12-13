package mobile

import (
	"net/url"
)

// ParsedRequest is a guest fetch request validated for shape, method, headers, and body size.
type ParsedRequest struct {
	// URL is the request URL.
	URL *url.URL
	// Method is the HTTP method.
	Method string
	// Headers lists the request headers that are allowed.
	Headers []HttpHeader
	// Body is the request body.
	Body []byte
}
