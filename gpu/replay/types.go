// Package replay replays validated WebGPU command batches against a Device/Queue
// backend, enforcing alignment, canvas-only attachment, and range rules.
package replay

import (
	"encoding/json"
	"fmt"
	"math"
)

const (
	// Alignment is WebGPU's minUniformBufferOffsetAlignment and minStorageBufferOffsetAlignment.
	Alignment uint64 = 256

	// MaxColorAttachments is WebGPU's maxColorAttachments fast-path inline capacity.
	MaxColorAttachments = 8

	canvasOnlyErr = "a canvas's texture can only be a render pass attachment"
)

// AlphaMode controls how a canvas composites alpha.
type AlphaMode uint8

const (
	// AlphaOpaque ignores the alpha channel of the canvas.
	AlphaOpaque AlphaMode = iota
	// AlphaPremultiplied reads the color channels as already multiplied by alpha.
	AlphaPremultiplied
)

// ErrorKind classifies a GPU replay failure.
type ErrorKind uint8

const (
	// ErrorProgram marks a batch the program wrote wrongly, such as a bad argument
	// or handle.
	ErrorProgram ErrorKind = iota
	// ErrorValidation marks a failure the device reported as a validation error.
	ErrorValidation
	// ErrorOutOfMemory marks a failure the device reported as out of memory.
	ErrorOutOfMemory
	// ErrorInternal marks a failure the device reported as an internal error.
	ErrorInternal
)

// ReplayError is returned when batch replay or device validation fails.
type ReplayError struct {
	// Kind is the class of the failure.
	Kind ErrorKind
	// Message describes the failure.
	Message string
}

// Error returns the failure message.
func (e ReplayError) Error() string { return e.Message }

// ArgKind identifies the JSON-like variant of an op argument.
type ArgKind uint8

const (
	// ArgNull is a null or missing value.
	ArgNull ArgKind = iota
	// ArgBool is a boolean.
	ArgBool
	// ArgNum is a number.
	ArgNum
	// ArgStr is a string.
	ArgStr
	// ArgList is a list of arguments.
	ArgList
	// ArgMap is a map of named arguments.
	ArgMap
)

// NullArg constructs a null Arg.
func NullArg() Arg { return Arg{Kind: ArgNull} }

// BoolArg constructs a boolean Arg.
func BoolArg(v bool) Arg { return Arg{Kind: ArgBool, Bool: v} }

// NumArg constructs a numeric Arg.
func NumArg(v float64) Arg { return Arg{Kind: ArgNum, Num: v} }

// StrArg constructs a string Arg.
func StrArg(v string) Arg { return Arg{Kind: ArgStr, Str: v} }

// ListArg constructs a list Arg.
func ListArg(items ...Arg) Arg { return Arg{Kind: ArgList, List: items} }

// MapArg constructs a map Arg.
func MapArg(m map[string]Arg) Arg { return Arg{Kind: ArgMap, Map: m} }

// FromJSON decodes a JSON payload into an Arg tree.
func FromJSON(data []byte) (Arg, error) {
	// Decode into generic Go values and convert recursively to Arg.
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return Arg{}, err
	}
	return fromAny(raw), nil
}

func fromAny(v any) Arg {
	switch x := v.(type) {
	case nil:
		return NullArg()
	case bool:
		return BoolArg(x)
	case float64:
		return NumArg(x)
	case string:
		return StrArg(x)
	case []any:
		out := make([]Arg, len(x))
		for i, item := range x {
			out[i] = fromAny(item)
		}
		return Arg{Kind: ArgList, List: out}
	case map[string]any:
		out := make(map[string]Arg, len(x))
		for k, val := range x {
			out[k] = fromAny(val)
		}
		return Arg{Kind: ArgMap, Map: out}
	default:
		return NullArg()
	}
}

func objOf(a *Arg, what string) (Obj, error) {
	if a == nil || a.Kind != ArgMap {
		return Obj{}, failMsg(fmt.Sprintf("%s must be an object", what))
	}
	return Obj{fields: a.Map}, nil
}

// Enumeration parses an optional string enum field using parse, returning def if absent.
func Enumeration[T any](o Obj, key string, def T, parse func(string) (T, bool)) (T, error) {
	// Read the optional string, then map it to the enum value or fail when it is
	// not one.
	s, ok, err := o.Str(key)
	if err != nil || !ok {
		return def, err
	}
	v, valid := parse(s)
	if !valid {
		return def, failMsg(fmt.Sprintf("invalid %s %q", key, s))
	}
	return v, nil
}

type failErr struct {
	missing bool
	handle  uint32
	msg     string
}

// Error describes a missing handle or returns the failure message.
func (f failErr) Error() string {
	if f.missing {
		return fmt.Sprintf("no handle %d", f.handle)
	}
	return f.msg
}

func failMsg(msg string) error   { return failErr{msg: msg} }
func failMissing(h uint32) error { return failErr{missing: true, handle: h} }

func numOf(a *Arg, what string) (float64, error) {
	if a == nil || a.Kind != ArgNum || math.IsNaN(a.Num) || math.IsInf(a.Num, 0) {
		return 0, failMsg(fmt.Sprintf("%s must be a finite number", what))
	}
	return a.Num, nil
}

func u32Of(a *Arg, what string) (uint32, error) {
	n, err := numOf(a, what)
	if err != nil {
		return 0, err
	}
	if n < 0 || n > math.MaxUint32 || math.Trunc(n) != n {
		return 0, failMsg(fmt.Sprintf("%s is outside u32", what))
	}
	return uint32(n), nil
}

func u64Of(a *Arg, what string) (uint64, error) {
	n, err := numOf(a, what)
	if err != nil {
		return 0, err
	}
	if n < 0 || math.Trunc(n) != n {
		return 0, failMsg(fmt.Sprintf("%s is outside u64", what))
	}
	return uint64(n), nil
}

func optU32(a *Arg, what string) (*uint32, error) {
	if a == nil || a.Kind == ArgNull {
		return nil, nil
	}
	v, err := u32Of(a, what)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func handleOf(a *Arg, what string) (uint32, error) {
	return u32Of(a, what)
}

func listOf(a *Arg, what string) ([]Arg, error) {
	if a == nil || a.Kind != ArgList {
		return nil, failMsg(fmt.Sprintf("%s must be a list", what))
	}
	return a.List, nil
}

func tripleOf(a *Arg, what string, def uint32) ([3]uint32, error) {
	// Start with the default for all three components, then read the items given.
	out := [3]uint32{def, def, def}
	if a == nil || a.Kind == ArgNull {
		return out, nil
	}
	items, err := listOf(a, what)
	if err != nil {
		return out, err
	}
	for i := 0; i < 3 && i < len(items); i++ {
		v, err := u32Of(&items[i], what)
		if err != nil {
			return out, err
		}
		out[i] = v
	}
	return out, nil
}

// Backend resource interfaces implemented by a WebGPU driver or test double.
type (
	// Buffer is a GPU buffer.
	Buffer interface {
		// Size returns the size of the buffer in bytes.
		Size() uint64
		// Destroy frees the buffer.
		Destroy()
	}
	// Texture is a GPU texture.
	Texture interface {
		// CreateView returns a view of the texture described by desc.
		CreateView(desc Obj) TextureView
		// Destroy frees the texture.
		Destroy()
	}
	// TextureView is a view of a texture.
	TextureView interface{}
	// Sampler is a texture sampler.
	Sampler interface{}
	// ShaderModule is a compiled shader.
	ShaderModule interface{}
	// BindGroupLayout is the layout of a bind group.
	BindGroupLayout interface{}
	// PipelineLayout is the bind group layouts a pipeline uses.
	PipelineLayout interface{}
	// RenderPipeline is a render pipeline.
	RenderPipeline interface {
		// GetBindGroupLayout returns the layout of the bind group at index.
		GetBindGroupLayout(index uint32) BindGroupLayout
	}
	// BindGroup is a set of resources bound to a layout.
	BindGroup interface{}

	// ErrorScope collects the errors of one kind raised while it is open.
	ErrorScope interface {
		// Pop closes the scope and returns the error it caught, or nil.
		Pop() *ReplayError
	}

	// RenderPass records the commands of one render pass.
	RenderPass interface {
		// SetPipeline selects the pipeline for later draws.
		SetPipeline(p RenderPipeline)
		// SetBindGroup binds a group at index with the given dynamic offsets.
		SetBindGroup(index uint32, group BindGroup, dynamicOffsets []uint32)
		// SetVertexBuffer binds the range of buf at offset and size to a vertex
		// slot.
		SetVertexBuffer(slot uint32, buf Buffer, offset, size uint64)
		// SetIndexBuffer binds the range of buf at offset and size as the index
		// buffer, whose index format is format.
		SetIndexBuffer(buf Buffer, format string, offset, size uint64)
		// SetViewport sets the viewport rectangle and depth range.
		SetViewport(x, y, w, h, minDepth, maxDepth float32)
		// SetScissorRect sets the scissor rectangle.
		SetScissorRect(x, y, w, h uint32)
		// Draw draws the vertices from first up to end, for the instances from
		// firstInstance up to instanceEnd.
		Draw(first, end, firstInstance, instanceEnd uint32)
		// DrawIndexed draws the indices from first up to end, offset by
		// baseVertex, for the instances from firstInstance up to instanceEnd.
		DrawIndexed(first, end uint32, baseVertex int32, firstInstance, instanceEnd uint32)
		// End finishes the render pass.
		End()
	}

	// CommandEncoder records commands for a submission.
	CommandEncoder interface {
		// CopyBufferToBuffer copies size bytes from src at srcOffset to dst at
		// dstOffset.
		CopyBufferToBuffer(src Buffer, srcOffset uint64, dst Buffer, dstOffset, size uint64)
		// CopyBufferToTexture copies size texels from src, read with layout, into
		// dst.
		CopyBufferToTexture(src Buffer, layout TexelCopyBufferLayout, dst TexelCopyTextureInfo, size Extent3D)
		// CopyTextureToTexture copies size texels from src to dst.
		CopyTextureToTexture(src, dst TexelCopyTextureInfo, size Extent3D)
		// BeginRenderPass starts a render pass with the attachments in desc.
		BeginRenderPass(desc RenderPassDesc) RenderPass
		// Finish ends the encoding and returns the command buffer to submit.
		Finish() any
	}

	// Device creates GPU resources and error scopes.
	Device interface {
		// PushErrorScope opens a scope that catches errors of the given kind.
		PushErrorScope(kind ErrorKind) ErrorScope
		// CreateBuffer creates a buffer of size bytes with the usage flags.
		CreateBuffer(size uint64, usage uint32) Buffer
		// CreateTexture creates a texture with the given size, format, usage
		// flags, mip level count and sample count.
		CreateTexture(size Extent3D, format string, usage, mipLevels, sampleCount uint32) Texture
		// CreateSampler creates a sampler from the descriptor.
		CreateSampler(desc Obj) Sampler
		// CreateShaderModule compiles the WGSL source into a shader module.
		CreateShaderModule(wgsl string) ShaderModule
		// CreateBindGroupLayout creates a bind group layout from the descriptor.
		CreateBindGroupLayout(desc Obj) BindGroupLayout
		// CreatePipelineLayout creates a pipeline layout from the bind group
		// layouts.
		CreatePipelineLayout(layouts []BindGroupLayout) PipelineLayout
		// CreateRenderPipeline creates a pipeline from the descriptor, the layout
		// (nil for an automatic layout) and the vertex and fragment shaders.
		CreateRenderPipeline(desc Obj, layout PipelineLayout, vertex, fragment ShaderModule) RenderPipeline
		// CreateBindGroup creates a bind group for layout holding the entries.
		CreateBindGroup(layout BindGroupLayout, entries []BindGroupEntry) BindGroup
		// CreateCommandEncoder starts a new command encoder.
		CreateCommandEncoder() CommandEncoder
	}

	// Queue takes writes and command submissions.
	Queue interface {
		// WriteBuffer writes data into buf at offset.
		WriteBuffer(buf Buffer, offset uint64, data []byte)
		// WriteTexture writes data into dst, read with layout and covering size.
		WriteTexture(dst TexelCopyTextureInfo, data []byte, layout TexelCopyBufferLayout, size Extent3D)
		// Submit submits the command buffer, which may be nil.
		Submit(cmd any)
	}
)
