package streaming

// BodySurface exposes the methods and live accessors of Response.body.
type BodySurface struct {
	// Locked reads whether the body is locked.
	Locked Getter
	// Cancel cancels the body.
	Cancel *HostFunction
	// Attach attaches a reader and reports false when the body is already locked.
	Attach func() (*Attached, bool)
	// Unsupported holds the unsupported body methods.
	Unsupported [3]NamedMethod
	// Iterate is the async iterator function.
	Iterate *HostFunction
}
