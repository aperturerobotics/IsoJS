package object

// HostString is a host string: valid UTF-8 text, or UTF-16 code units that
// may contain unpaired surrogates.
type HostString struct {
	s       string
	units   []uint16
	isUnits bool
}

// AsString returns the text and true, or false if the string holds an
// unpaired surrogate.
func (h HostString) AsString() (string, bool) {
	if h.isUnits {
		return "", false
	}
	return h.s, true
}
