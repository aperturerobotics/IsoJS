package host

// ProxyData is a proxy object's payload.
type ProxyData struct {
	// Target is the proxied object.
	Target ID
	// Handler is the object holding the traps.
	Handler ID
	// Revoked reports that the proxy was revoked.
	Revoked bool
}
