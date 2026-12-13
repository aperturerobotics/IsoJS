package replay

// TexelCopyTextureInfo describes a texture copy endpoint.
type TexelCopyTextureInfo struct {
	// Texture is the texture copied to or from.
	Texture Texture
	// MipLevel is the mip level copied.
	MipLevel uint32
	// Origin is the first texel copied.
	Origin Origin3D
}
