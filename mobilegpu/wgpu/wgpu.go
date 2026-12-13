// Package wgpu declares the WebGPU device interface that native mobile
// backends implement so canvases can be presented into platform surfaces.
package wgpu

import "strings"

// TextureFormat names a WebGPU texture format, e.g. "bgra8unorm".
type TextureFormat string

// Common surface texture formats.
const (
	// FormatBGRA8Unorm is the 8-bit BGRA format.
	FormatBGRA8Unorm TextureFormat = "bgra8unorm"
	// FormatBGRA8UnormSRGB is the 8-bit BGRA format with sRGB encoding.
	FormatBGRA8UnormSRGB TextureFormat = "bgra8unorm-srgb"
	// FormatRGBA8Unorm is the 8-bit RGBA format.
	FormatRGBA8Unorm TextureFormat = "rgba8unorm"
	// FormatRGBA8UnormSRGB is the 8-bit RGBA format with sRGB encoding.
	FormatRGBA8UnormSRGB TextureFormat = "rgba8unorm-srgb"
)

// IsSRGB reports whether f applies sRGB encoding on write.
func (f TextureFormat) IsSRGB() bool {
	return strings.HasSuffix(string(f), "-srgb")
}

// Extent3D is the size of a texture or copy region.
type Extent3D struct {
	// Width is the extent along the X axis in texels.
	Width uint32
	// Height is the extent along the Y axis in texels.
	Height uint32
	// DepthOrArrayLayers is the extent along the Z axis in texels, or the number
	// of array layers.
	DepthOrArrayLayers uint32
}

// ColorTransparent is fully transparent black.
var ColorTransparent = Color{}

// ErrorFilter selects which class of device errors an error scope captures.
type ErrorFilter uint8

const (
	// ErrorFilterValidation captures validation errors.
	ErrorFilterValidation ErrorFilter = iota
	// ErrorFilterOutOfMemory captures out of memory errors.
	ErrorFilterOutOfMemory
	// ErrorFilterInternal captures internal errors.
	ErrorFilterInternal
)

// ErrorScope is a pushed device error scope. Pop ends the scope and returns
// the first error it captured, or nil.
type ErrorScope interface {
	// Pop ends the scope and returns the first error it captured, or nil.
	Pop() *DeviceError
}

// ShaderStage is a bitmask of shader stages a binding is visible to.
type ShaderStage uint32

const (
	// ShaderStageVertex sees the vertex stage.
	ShaderStageVertex ShaderStage = 1 << iota
	// ShaderStageFragment sees the fragment stage.
	ShaderStageFragment
	// ShaderStageCompute sees the compute stage.
	ShaderStageCompute
)

// StoreOp selects what happens to an attachment at the end of a render pass.
type StoreOp uint8

const (
	// StoreOpStore keeps the drawn result in the attachment.
	StoreOpStore StoreOp = iota
	// StoreOpDiscard discards the drawn result.
	StoreOpDiscard
)

// IndexFormat is the element type of an index buffer.
type IndexFormat uint8

const (
	// IndexFormatUint16 reads each index as 16 bits.
	IndexFormatUint16 IndexFormat = iota
	// IndexFormatUint32 reads each index as 32 bits.
	IndexFormatUint32
)

// Opaque GPU resources. Backends implement the marker methods on their own handle types.
type (
	// Buffer is a GPU buffer.
	Buffer interface {
		// BufferMarker marks a backend handle as a Buffer.
		BufferMarker()
	}
	// TextureView is a view of a texture usable as a binding or attachment.
	TextureView interface {
		// TextureViewMarker marks a backend handle as a TextureView.
		TextureViewMarker()
	}
	// Sampler is a texture sampler.
	Sampler interface {
		// SamplerMarker marks a backend handle as a Sampler.
		SamplerMarker()
	}
	// ShaderModule is a compiled WGSL module.
	ShaderModule interface {
		// ShaderModuleMarker marks a backend handle as a ShaderModule.
		ShaderModuleMarker()
	}
	// BindGroupLayout describes the bindings of a bind group.
	BindGroupLayout interface {
		// BindGroupLayoutMarker marks a backend handle as a BindGroupLayout.
		BindGroupLayoutMarker()
	}
	// BindGroup is a set of resources bound together.
	BindGroup interface {
		// BindGroupMarker marks a backend handle as a BindGroup.
		BindGroupMarker()
	}
	// PipelineLayout lists the bind group layouts used by a pipeline.
	PipelineLayout interface {
		// PipelineLayoutMarker marks a backend handle as a PipelineLayout.
		PipelineLayoutMarker()
	}
	// CommandBuffer is a finished, submittable command list.
	CommandBuffer interface {
		// CommandBufferMarker marks a backend handle as a CommandBuffer.
		CommandBufferMarker()
	}
)

// RenderPipeline is a compiled render pipeline.
type RenderPipeline interface {
	// GetBindGroupLayout returns the layout of the bind group at index.
	GetBindGroupLayout(index uint32) BindGroupLayout
}

// Texture is a GPU texture.
type Texture interface {
	// Size returns the size of the texture.
	Size() Extent3D
	// Format returns the format of the texture.
	Format() TextureFormat
	// CreateView returns a view of the texture configured by desc.
	CreateView(desc ViewDescriptor) TextureView
	// Destroy frees the texture.
	Destroy()
}

// RenderPass records draw commands into a CommandEncoder.
type RenderPass interface {
	// SetPipeline selects the pipeline for later draws.
	SetPipeline(pipeline RenderPipeline)
	// SetBindGroup binds group at index with the given dynamic offsets.
	SetBindGroup(index uint32, group BindGroup, dynamicOffsets []uint32)
	// SetVertexBuffer binds the range of buffer at offset and size to a vertex
	// slot.
	SetVertexBuffer(slot uint32, buffer Buffer, offset, size uint64)
	// SetIndexBuffer binds the range of buffer at offset and size as the index
	// buffer, read with format.
	SetIndexBuffer(buffer Buffer, format IndexFormat, offset, size uint64)
	// SetViewport sets the viewport rectangle and depth range.
	SetViewport(x, y, width, height, minDepth, maxDepth float32)
	// SetScissorRect sets the scissor rectangle.
	SetScissorRect(x, y, width, height uint32)
	// Draw draws vertexCount vertices from firstVertex for instanceCount
	// instances from firstInstance.
	Draw(firstVertex, vertexCount, firstInstance, instanceCount uint32)
	// DrawIndexed draws indexCount indices from firstIndex, offset by
	// baseVertex, for instanceCount instances from firstInstance.
	DrawIndexed(firstIndex, indexCount uint32, baseVertex int32, firstInstance, instanceCount uint32)
	// End finishes the pass.
	End()
}

// CommandEncoder records GPU commands into a CommandBuffer.
type CommandEncoder interface {
	// CopyBufferToBuffer copies size bytes from src at srcOffset to dst at
	// dstOffset.
	CopyBufferToBuffer(src Buffer, srcOffset uint64, dst Buffer, dstOffset uint64, size uint64)
	// CopyBufferToTexture copies size texels from src, read with layout, into dst.
	CopyBufferToTexture(src Buffer, layout BufferLayout, dst TexelCopyTextureInfo, size Extent3D)
	// CopyTextureToTexture copies size texels from src to dst.
	CopyTextureToTexture(src, dst TexelCopyTextureInfo, size Extent3D)
	// BeginRenderPass starts a render pass configured by desc.
	BeginRenderPass(desc RenderPassDescriptor) RenderPass
	// Finish ends the encoding and returns the command buffer to submit.
	Finish() CommandBuffer
}

// Device creates GPU resources and captures device errors.
type Device interface {
	// PushErrorScope opens an error scope that captures errors matching filter.
	PushErrorScope(filter ErrorFilter) ErrorScope
	// CreateBuffer creates a buffer from the descriptor.
	CreateBuffer(desc BufferDescriptor) Buffer
	// CreateTexture creates a texture from the descriptor.
	CreateTexture(desc TextureDescriptor) Texture
	// CreateSampler creates a sampler from the descriptor.
	CreateSampler(desc SamplerDescriptor) Sampler
	// CreateShaderModule compiles the WGSL source into a shader module.
	CreateShaderModule(wgsl string) ShaderModule
	// CreateBindGroupLayout creates a bind group layout from the entries.
	CreateBindGroupLayout(entries []BindGroupLayoutEntry) BindGroupLayout
	// CreatePipelineLayout creates a pipeline layout from the bind group layouts.
	CreatePipelineLayout(layouts []BindGroupLayout) PipelineLayout
	// CreateRenderPipeline creates a render pipeline from the descriptor.
	CreateRenderPipeline(desc RenderPipelineDescriptor) RenderPipeline
	// CreateBindGroup creates a bind group for layout holding the entries.
	CreateBindGroup(layout BindGroupLayout, entries []BindGroupEntry) BindGroup
	// CreateCommandEncoder starts a new command encoder.
	CreateCommandEncoder() CommandEncoder
}

// Queue uploads data and submits command buffers.
type Queue interface {
	// WriteBuffer writes data into buffer at offset.
	WriteBuffer(buffer Buffer, offset uint64, data []byte)
	// WriteTexture writes data into dst, read with layout and covering size.
	WriteTexture(dst TexelCopyTextureInfo, data []byte, layout BufferLayout, size Extent3D)
	// Submit submits the command buffers.
	Submit(buffers []CommandBuffer)
}
