package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// UrlData is a URL object's serialized URL and its URLSearchParams object,
// if one was made.
type UrlData struct {
	URL    string
	Params *value.Id
}
