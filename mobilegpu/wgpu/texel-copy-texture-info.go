package wgpu

// TexelCopyTextureInfo selects the texture region of a copy.
type TexelCopyTextureInfo struct {
	Texture  Texture
	MipLevel uint32
	Origin   Origin3D
}
