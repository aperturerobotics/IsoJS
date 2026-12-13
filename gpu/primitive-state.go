package gpu

// PrimitiveState describes parsed primitive assembly settings.
type PrimitiveState struct {
	// Topology is how vertices form primitives.
	Topology PrimitiveTopology
	// StripIndexFormat is the index format of strip topologies, when
	// HasStripFormat is set.
	StripIndexFormat IndexFormat
	// HasStripFormat says the pipeline set StripIndexFormat.
	HasStripFormat bool
	// FrontFace is which winding order faces forward.
	FrontFace FrontFace
	// CullMode is which faces are culled, when HasCullMode is set.
	CullMode CullMode
	// HasCullMode says the pipeline culls some faces.
	HasCullMode bool
}
