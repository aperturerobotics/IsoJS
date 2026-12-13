package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// SearchParamsData is a URLSearchParams object's pairs and its URL object,
// if it belongs to one.
type SearchParamsData struct {
	List [][2]string
	URL  *value.Id
}
