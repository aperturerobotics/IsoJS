package program

// RunningCall identifies an active host call that prevents a run from suspending.
type RunningCall struct {
	// Key is the call's unique key in "<runId>:<callId>" format.
	Key string
	// Path is how the program names the function (e.g., "fetch", "fs.readFile").
	Path string
}
