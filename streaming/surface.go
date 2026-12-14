package streaming

// Surface holds all methods, live accessors, optional body surface, and suspend
// guard constructed when a StreamingResponse crosses into a program.
type Surface struct {
	// Methods lists the methods of the response.
	Methods []NamedMethod
	// BodyUsed reads whether the body has been used.
	BodyUsed Getter
	// Body is the body surface, or nil when the response has no body.
	Body *BodySurface
	// Held keeps the VM from suspending while the body can still deliver data.
	Held *SuspendGuard
}
