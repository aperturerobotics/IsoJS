package host

// Restart is a call in flight a resumed run starts again.
type Restart struct {
	// Promise is the promise to settle with the call result.
	Promise ID
	// Call is the call sequence number.
	Call uint64
	// Label is the call label.
	Label string
	// Path is where the function is among the globals.
	Path []HostString
	// Args are the arguments to call it with.
	Args []HostValue
	// Owner names the module that registered the function.
	Owner string
	// Site is where the call was made.
	Site *CallSite
	// Start says how the call begins again.
	Start Start
	// Raw holds the unconverted path of the callee.
	Raw []HostString
}
