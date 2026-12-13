package wgpu

// SamplerDescriptor configures a sampler; filters are "nearest" or "linear".
type SamplerDescriptor struct {
	Label     string
	MagFilter string
	MinFilter string
}
