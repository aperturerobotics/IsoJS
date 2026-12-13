package streaming

// BodySurface exposes the methods and live accessors of Response.body.
type BodySurface struct {
	Locked      Getter
	Cancel      *HostFunction
	Attach      func() (*Attached, bool)
	Unsupported [3]NamedMethod
	Iterate     *HostFunction
}
