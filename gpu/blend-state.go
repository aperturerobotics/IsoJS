package gpu

// BlendState describes color and alpha blending.
type BlendState struct {
	// Color is the blend of the color channels.
	Color BlendComponent
	// Alpha is the blend of the alpha channel.
	Alpha BlendComponent
}
