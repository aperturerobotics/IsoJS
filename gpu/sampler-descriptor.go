package gpu

// SamplerDescriptor describes a parsed WebGPU sampler.
type SamplerDescriptor struct {
	AddressModeU    AddressMode
	AddressModeV    AddressMode
	AddressModeW    AddressMode
	MagFilter       FilterMode
	MinFilter       FilterMode
	MipmapFilter    MipmapFilterMode
	LodMinClamp     float32
	LodMaxClamp     float32
	Compare         CompareFunction
	HasCompare      bool
	AnisotropyClamp uint16
}
