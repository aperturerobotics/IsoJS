// Package wgpu declares the WebGPU device interface that native mobile
// backends implement so canvases can be presented into platform surfaces.
package wgpu

import "strings"

// TextureFormat names a WebGPU texture format, e.g. "bgra8unorm".
type TextureFormat string

// Common surface texture formats.
const (
	FormatBGRA8Unorm     TextureFormat = "bgra8unorm"
	FormatBGRA8UnormSRGB TextureFormat = "bgra8unorm-srgb"
	FormatRGBA8Unorm     TextureFormat = "rgba8unorm"
	FormatRGBA8UnormSRGB TextureFormat = "rgba8unorm-srgb"
)

// IsSRGB reports whether f applies sRGB encoding on write.
func (f TextureFormat) IsSRGB() bool {
	return strings.HasSuffix(string(f), "-srgb")
}

// Extent3D is the size of a texture or copy region.
type Extent3D struct {
	Width              uint32
	Height             uint32
	DepthOrArrayLayers uint32
}

// Origin3D is a texel offset inside a texture.
type Origin3D struct {
	X, Y, Z uint32
}

// Color is a linear RGBA color.
type Color struct {
	R, G, B, A float64
}

// ColorTransparent is fully transparent black.
var ColorTransparent = Color{}

// ErrorFilter selects which class of device errors an error scope captures.
type ErrorFilter uint8

const (
	ErrorFilterValidation ErrorFilter = iota
	ErrorFilterOutOfMemory
	ErrorFilterInternal
)

// DeviceError is an error captured by an ErrorScope.
type DeviceError struct {
	Filter  ErrorFilter
	Message string
}

func (e *DeviceError) Error() string { return e.Message }

// ErrorScope is a pushed device error scope. Pop ends the scope and returns
// the first error it captured, or nil.
type ErrorScope interface {
	Pop() *DeviceError
}

// ShaderStage is a bitmask of shader stages a binding is visible to.
type ShaderStage uint32

const (
	ShaderStageVertex ShaderStage = 1 << iota
	ShaderStageFragment
	ShaderStageCompute
)

// StoreOp selects what happens to an attachment at the end of a render pass.
type StoreOp uint8

const (
	StoreOpStore StoreOp = iota
	StoreOpDiscard
)

// IndexFormat is the element type of an index buffer.
type IndexFormat uint8

const (
	IndexFormatUint16 IndexFormat = iota
	IndexFormatUint32
)

// Opaque GPU resources. Backends implement the marker methods on their own handle types.
type (
	// Buffer is a GPU buffer.
	Buffer interface{ BufferMarker() }
	// TextureView is a view of a texture usable as a binding or attachment.
	TextureView interface{ TextureViewMarker() }
	// Sampler is a texture sampler.
	Sampler interface{ SamplerMarker() }
	// ShaderModule is a compiled WGSL module.
	ShaderModule interface{ ShaderModuleMarker() }
	// BindGroupLayout describes the bindings of a bind group.
	BindGroupLayout interface{ BindGroupLayoutMarker() }
	// BindGroup is a set of resources bound together.
	BindGroup interface{ BindGroupMarker() }
	// PipelineLayout lists the bind group layouts used by a pipeline.
	PipelineLayout interface{ PipelineLayoutMarker() }
	// CommandBuffer is a finished, submittable command list.
	CommandBuffer interface{ CommandBufferMarker() }
)

// RenderPipeline is a compiled render pipeline.
type RenderPipeline interface {
	GetBindGroupLayout(index uint32) BindGroupLayout
}

// Texture is a GPU texture.
type Texture interface {
	Size() Extent3D
	Format() TextureFormat
	CreateView(desc ViewDescriptor) TextureView
	Destroy()
}

// ViewDescriptor configures a texture view. Zero values inherit from the texture.
type ViewDescriptor struct {
	Label  string
	Format TextureFormat
}

// BufferDescriptor configures a buffer allocation.
type BufferDescriptor struct {
	Label string
	Size  uint64
	Usage uint32
}

// TextureDescriptor configures a texture allocation.
type TextureDescriptor struct {
	Label  string
	Size   Extent3D
	Format TextureFormat
	Usage  uint32
}

// SamplerDescriptor configures a sampler; filters are "nearest" or "linear".
type SamplerDescriptor struct {
	Label     string
	MagFilter string
	MinFilter string
}

// BindGroupLayoutEntry describes one binding slot; Kind is "buffer", "texture", or "sampler".
type BindGroupLayoutEntry struct {
	Binding    uint32
	Visibility ShaderStage
	Kind       string
}

// BindGroupEntry binds one resource to a slot. Exactly one of View, Sampler,
// or Buffer is set.
type BindGroupEntry struct {
	Binding uint32
	View    TextureView
	Sampler Sampler
	Buffer  Buffer
	Offset  uint64
	Size    uint64
}

// VertexState selects the vertex stage entry point.
type VertexState struct {
	Module     ShaderModule
	EntryPoint string
}

// ColorTargetState describes one color output of a fragment stage.
type ColorTargetState struct {
	Format TextureFormat
}

// FragmentState selects the fragment stage entry point and its color targets.
type FragmentState struct {
	Module     ShaderModule
	EntryPoint string
	Targets    []*ColorTargetState
}

// RenderPipelineDescriptor configures a render pipeline.
type RenderPipelineDescriptor struct {
	Label    string
	Layout   PipelineLayout
	Vertex   VertexState
	Fragment *FragmentState
}

// ColorOperations selects the load and store behavior of a color attachment.
type ColorOperations struct {
	Clear      bool
	ClearValue Color
	Store      StoreOp
}

// ColorAttachment is one color attachment of a render pass.
type ColorAttachment struct {
	View TextureView
	Ops  ColorOperations
}

// RenderPassDescriptor configures a render pass.
type RenderPassDescriptor struct {
	Label            string
	ColorAttachments []*ColorAttachment
}

// BufferLayout describes the texel layout of buffer data copied to or from a texture.
type BufferLayout struct {
	Offset       uint64
	BytesPerRow  uint32
	RowsPerImage uint32
}

// TexelCopyTextureInfo selects the texture region of a copy.
type TexelCopyTextureInfo struct {
	Texture  Texture
	MipLevel uint32
	Origin   Origin3D
}

// RenderPass records draw commands into a CommandEncoder.
type RenderPass interface {
	SetPipeline(pipeline RenderPipeline)
	SetBindGroup(index uint32, group BindGroup, dynamicOffsets []uint32)
	SetVertexBuffer(slot uint32, buffer Buffer, offset, size uint64)
	SetIndexBuffer(buffer Buffer, format IndexFormat, offset, size uint64)
	SetViewport(x, y, width, height, minDepth, maxDepth float32)
	SetScissorRect(x, y, width, height uint32)
	// Draw draws vertexCount vertices from firstVertex for instanceCount
	// instances from firstInstance.
	Draw(firstVertex, vertexCount, firstInstance, instanceCount uint32)
	// DrawIndexed draws indexCount indices from firstIndex, offset by
	// baseVertex, for instanceCount instances from firstInstance.
	DrawIndexed(firstIndex, indexCount uint32, baseVertex int32, firstInstance, instanceCount uint32)
	End()
}

// CommandEncoder records GPU commands into a CommandBuffer.
type CommandEncoder interface {
	CopyBufferToBuffer(src Buffer, srcOffset uint64, dst Buffer, dstOffset uint64, size uint64)
	CopyBufferToTexture(src Buffer, layout BufferLayout, dst TexelCopyTextureInfo, size Extent3D)
	CopyTextureToTexture(src, dst TexelCopyTextureInfo, size Extent3D)
	BeginRenderPass(desc RenderPassDescriptor) RenderPass
	Finish() CommandBuffer
}

// Device creates GPU resources and captures device errors.
type Device interface {
	PushErrorScope(filter ErrorFilter) ErrorScope
	CreateBuffer(desc BufferDescriptor) Buffer
	CreateTexture(desc TextureDescriptor) Texture
	CreateSampler(desc SamplerDescriptor) Sampler
	CreateShaderModule(wgsl string) ShaderModule
	CreateBindGroupLayout(entries []BindGroupLayoutEntry) BindGroupLayout
	CreatePipelineLayout(layouts []BindGroupLayout) PipelineLayout
	CreateRenderPipeline(desc RenderPipelineDescriptor) RenderPipeline
	CreateBindGroup(layout BindGroupLayout, entries []BindGroupEntry) BindGroup
	CreateCommandEncoder() CommandEncoder
}

// Queue uploads data and submits command buffers.
type Queue interface {
	WriteBuffer(buffer Buffer, offset uint64, data []byte)
	WriteTexture(dst TexelCopyTextureInfo, data []byte, layout BufferLayout, size Extent3D)
	Submit(buffers []CommandBuffer)
}
