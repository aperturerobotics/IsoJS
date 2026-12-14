package vmrt

// HostString represents a string crossing the host boundary, preserving
// unpaired UTF-16 surrogates when present.
type HostString struct {
	// UTF8 is the text as UTF-8.
	UTF8 string
	// Units holds the UTF-16 units when the string has unpaired surrogates,
	// otherwise nil.
	Units []uint16
}
