package host

// ProxyData is a proxy object's payload.
type ProxyData struct {
	Target  ID
	Handler ID
	Revoked bool
}
