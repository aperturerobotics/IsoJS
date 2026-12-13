package host

// Restart is a call in flight a resumed run starts again.
type Restart struct {
	Promise ID
	Call    uint64
	Label   string
	Path    []HostString
	Args    []HostValue
	Owner   string
	Site    *CallSite
	Start   Start
	Raw     []HostString
}
