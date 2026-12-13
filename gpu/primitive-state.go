package gpu

// PrimitiveState describes parsed primitive assembly settings.
type PrimitiveState struct {
	Topology         PrimitiveTopology
	StripIndexFormat IndexFormat
	HasStripFormat   bool
	FrontFace        FrontFace
	CullMode         CullMode
	HasCullMode      bool
}
