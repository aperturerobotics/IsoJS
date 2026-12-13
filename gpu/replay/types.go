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
	AlphaOpaque AlphaMode = iota
	AlphaPremultiplied
)

// ErrorKind classifies a GPU replay failure.
type ErrorKind uint8

const (
	ErrorProgram ErrorKind = iota
	ErrorValidation
	ErrorOutOfMemory
	ErrorInternal
)

// ReplayError is returned when batch replay or device validation fails.
type ReplayError struct {
	Kind    ErrorKind
	Message string
}

func (e ReplayError) Error() string { return e.Message }

// ArgKind identifies the JSON-like variant of an op argument.
type ArgKind uint8

const (
	ArgNull ArgKind = iota
	ArgBool
	ArgNum
	ArgStr
	ArgList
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
	Buffer interface {
		Size() uint64
		Destroy()
	}
	Texture interface {
		CreateView(desc Obj) TextureView
		Destroy()
	}
	TextureView     interface{}
	Sampler         interface{}
	ShaderModule    interface{}
	BindGroupLayout interface{}
	PipelineLayout  interface{}
	RenderPipeline  interface {
		GetBindGroupLayout(index uint32) BindGroupLayout
	}
	BindGroup interface{}

	ErrorScope interface {
		Pop() *ReplayError
	}

	RenderPass interface {
		SetPipeline(p RenderPipeline)
		SetBindGroup(index uint32, group BindGroup, dynamicOffsets []uint32)
		SetVertexBuffer(slot uint32, buf Buffer, offset, size uint64)
		SetIndexBuffer(buf Buffer, format string, offset, size uint64)
		SetViewport(x, y, w, h, minDepth, maxDepth float32)
		SetScissorRect(x, y, w, h uint32)
		Draw(first, end, firstInstance, instanceEnd uint32)
		DrawIndexed(first, end uint32, baseVertex int32, firstInstance, instanceEnd uint32)
		End()
	}

	CommandEncoder interface {
		CopyBufferToBuffer(src Buffer, srcOffset uint64, dst Buffer, dstOffset, size uint64)
		CopyBufferToTexture(src Buffer, layout TexelCopyBufferLayout, dst TexelCopyTextureInfo, size Extent3D)
		CopyTextureToTexture(src, dst TexelCopyTextureInfo, size Extent3D)
		BeginRenderPass(desc RenderPassDesc) RenderPass
		Finish() any
	}

	Device interface {
		PushErrorScope(kind ErrorKind) ErrorScope
		CreateBuffer(size uint64, usage uint32) Buffer
		CreateTexture(size Extent3D, format string, usage, mipLevels, sampleCount uint32) Texture
		CreateSampler(desc Obj) Sampler
		CreateShaderModule(wgsl string) ShaderModule
		CreateBindGroupLayout(desc Obj) BindGroupLayout
		CreatePipelineLayout(layouts []BindGroupLayout) PipelineLayout
		CreateRenderPipeline(desc Obj, layout PipelineLayout, vertex, fragment ShaderModule) RenderPipeline
		CreateBindGroup(layout BindGroupLayout, entries []BindGroupEntry) BindGroup
		CreateCommandEncoder() CommandEncoder
	}

	Queue interface {
		WriteBuffer(buf Buffer, offset uint64, data []byte)
		WriteTexture(dst TexelCopyTextureInfo, data []byte, layout TexelCopyBufferLayout, size Extent3D)
		Submit(cmd any)
	}
)
