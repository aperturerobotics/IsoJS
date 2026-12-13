package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// SearchParamsData is a URLSearchParams object's pairs and its URL object,
// if it belongs to one.
type SearchParamsData struct {
	// List holds the name and value of each pair, in order.
	List [][2]string
	// URL is the URL object these parameters belong to, or nil.
	URL *value.Id
}
