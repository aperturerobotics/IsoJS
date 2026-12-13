package gpu

// SamplerDescriptor describes a parsed WebGPU sampler.
type SamplerDescriptor struct {
	// AddressModeU is the address mode of the U axis.
	AddressModeU AddressMode
	// AddressModeV is the address mode of the V axis.
	AddressModeV AddressMode
	// AddressModeW is the address mode of the W axis.
	AddressModeW AddressMode
	// MagFilter is the filter used when the texture is magnified.
	MagFilter FilterMode
	// MinFilter is the filter used when the texture is minified.
	MinFilter FilterMode
	// MipmapFilter is the filter used between mip levels.
	MipmapFilter MipmapFilterMode
	// LodMinClamp is the smallest level of detail.
	LodMinClamp float32
	// LodMaxClamp is the largest level of detail.
	LodMaxClamp float32
	// Compare is the comparison of a comparison sampler, when HasCompare is set.
	Compare CompareFunction
	// HasCompare says the sampler set Compare.
	HasCompare bool
	// AnisotropyClamp is the most anisotropic samples taken.
	AnisotropyClamp uint16
}
