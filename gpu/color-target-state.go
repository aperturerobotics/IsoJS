package gpu

// ColorTargetState describes a fragment shader color target.
type ColorTargetState struct {
	// Format is the target's texture format.
	Format FormatName
	// Blend is the target's blending, or nil for none.
	Blend *BlendState
	// WriteMask is the bit set of color channels the target writes.
	WriteMask uint32
}
