package gpu

// VertexAttribute describes a single attribute in a vertex buffer layout.
type VertexAttribute struct {
	// Format is the attribute's data format.
	Format VertexFormat
	// Offset is the attribute's byte offset in the vertex.
	Offset uint64
	// ShaderLocation is the shader location the attribute feeds.
	ShaderLocation uint32
}
