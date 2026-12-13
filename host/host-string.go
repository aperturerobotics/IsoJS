package host

// HostString is text crossing the host boundary.
type HostString struct {
	text string
}

// NewHostString wraps text.
func NewHostString(text string) HostString { return HostString{text: text} }

// String returns the text.
func (s HostString) String() string { return s.text }

// Len returns the text's UTF-8 byte length.
func (s HostString) Len() int { return len(s.text) }
