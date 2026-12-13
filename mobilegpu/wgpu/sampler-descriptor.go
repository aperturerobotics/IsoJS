package wgpu

// SamplerDescriptor configures a sampler; filters are "nearest" or "linear".
type SamplerDescriptor struct {
	// Label is a debug name for the sampler.
	Label string
	// MagFilter is the filter used when the texture is magnified.
	MagFilter string
	// MinFilter is the filter used when the texture is minified.
	MinFilter string
}
