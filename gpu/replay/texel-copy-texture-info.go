package replay

// TexelCopyTextureInfo describes a texture copy endpoint.
type TexelCopyTextureInfo struct {
	Texture  Texture
	MipLevel uint32
	Origin   Origin3D
}
