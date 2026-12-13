package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// UrlData is a URL object's serialized URL and its URLSearchParams object,
// if one was made.
type UrlData struct {
	// URL is the serialized URL.
	URL string
	// Params is the URLSearchParams object of the URL, or nil until one is made.
	Params *value.Id
}
