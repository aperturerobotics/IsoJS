package gpu

// VertexBufferLayout describes a parsed vertex buffer layout.
type VertexBufferLayout struct {
	// ArrayStride is the byte distance between consecutive vertices.
	ArrayStride uint64
	// StepMode is whether the buffer steps per vertex or per instance.
	StepMode VertexStepMode
	// Attributes is the attributes read from the buffer.
	Attributes []VertexAttribute
}
