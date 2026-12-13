package gpu

// ColorTargetState describes a fragment shader color target.
type ColorTargetState struct {
	Format    FormatName
	Blend     *BlendState
	WriteMask uint32
}
