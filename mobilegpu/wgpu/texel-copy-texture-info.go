package wgpu

// TexelCopyTextureInfo selects the texture region of a copy.
type TexelCopyTextureInfo struct {
	// Texture is the texture the copy reads or writes.
	Texture Texture
	// MipLevel is the mip level of the texture the copy uses.
	MipLevel uint32
	// Origin is the offset of the copy within the texture.
	Origin Origin3D
}
