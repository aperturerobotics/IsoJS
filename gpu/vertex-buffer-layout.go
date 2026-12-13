package gpu

// VertexBufferLayout describes a parsed vertex buffer layout.
type VertexBufferLayout struct {
	ArrayStride uint64
	StepMode    VertexStepMode
	Attributes  []VertexAttribute
}
