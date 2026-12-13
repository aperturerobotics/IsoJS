package vmrt

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// HostString represents a string crossing the host boundary, preserving
// unpaired UTF-16 surrogates when present.
type HostString struct {
	// UTF8 is the text as UTF-8.
	UTF8 string
	// Units holds the UTF-16 units when the string has unpaired surrogates,
	// otherwise nil.
	Units []uint16
}

// NewHostString constructs a HostString from valid UTF-8 text.
func NewHostString(s string) HostString {
	return HostString{UTF8: s}
}

// ToRunText encodes the HostString into canonical internal run text.
func (h HostString) ToRunText() string {
	if h.Units != nil {
		return pstr.FromUnits(h.Units)
	}
	return pstr.ExternalText(h.UTF8)
}
