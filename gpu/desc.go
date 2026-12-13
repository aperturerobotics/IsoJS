package gpu

import (
	"fmt"
	"math"
)

const (
	maxSafeInt = (uint64(1) << 53) - 1
	maxU32     = uint64(math.MaxUint32)
	maxU16     = uint32(math.MaxUint16)
	maxI32     = float64(math.MaxInt32)
	minI32     = float64(math.MinInt32)

	defaultLodMaxClamp = 32.0
	defaultWriteMask   = 0xF
	defaultSampleMask  = 0xFFFFFFFF
	maxShaderStageBits = 7
)

// Fail describes why parsing an op argument or WebGPU descriptor failed.
type Fail struct {
	// Message is the failure's message.
	Message string
	// Missing is the handle that does not exist, when IsMiss is set.
	Missing uint32
	// IsMiss says a handle was missing rather than an argument malformed.
	IsMiss bool
}

// Error implements the error interface.
func (f *Fail) Error() string {
	if f.IsMiss {
		return fmt.Sprintf("missing handle %d", f.Missing)
	}
	return f.Message
}

func failMsg(msg string) error {
	return &Fail{Message: msg}
}

// MissingHandle returns a Fail indicating that handle h does not exist.
func MissingHandle(h uint32) error {
	return &Fail{Missing: h, IsMiss: true}
}

// Int parses a non-negative integer Arg up to max.
func Int(a *Arg, what string, max uint64) (uint64, error) {
	if a != nil && a.Kind == ArgNum && a.N >= 0 && math.Trunc(a.N) == a.N && a.N <= float64(max) {
		return uint64(a.N), nil
	}
	return 0, failMsg(fmt.Sprintf("%s must be an integer from 0 to %d", what, max))
}

// U32Of parses an unsigned 32-bit integer Arg.
func U32Of(a *Arg, what string) (uint32, error) {
	n, err := Int(a, what, maxU32)
	return uint32(n), err
}

// U64Of parses an unsigned integer Arg up to JavaScript's MAX_SAFE_INTEGER.
func U64Of(a *Arg, what string) (uint64, error) {
	return Int(a, what, maxSafeInt)
}

// Num parses a numeric Arg.
func Num(a *Arg, what string) (float64, error) {
	if a != nil && a.Kind == ArgNum {
		return a.N, nil
	}
	return 0, failMsg(fmt.Sprintf("%s must be a number", what))
}

// Handle parses a non-zero uint32 handle Arg.
func Handle(a *Arg, what string) (uint32, error) {
	if a != nil && a.Kind == ArgNum && a.N >= 1 && math.Trunc(a.N) == a.N && a.N <= float64(maxU32) {
		return uint32(a.N), nil
	}
	return 0, failMsg(fmt.Sprintf("%s must be a handle", what))
}

// ListOf extracts a slice of Args from a list or null/nil Arg.
func ListOf(a *Arg, what string) ([]Arg, error) {
	if a == nil || a.Kind == ArgNull {
		return nil, nil
	}
	if a.Kind == ArgList {
		return a.L, nil
	}
	return nil, failMsg(fmt.Sprintf("%s must be a list", what))
}

// Triple parses a [x, y, z] list with missing elements filled with missing.
func Triple(a *Arg, what string, missing uint32) ([3]uint32, error) {
	// Parse list and ensure at most 3 components.
	items, err := ListOf(a, what)
	if err != nil {
		return [3]uint32{}, err
	}
	if len(items) > 3 {
		return [3]uint32{}, failMsg(fmt.Sprintf("%s has more than 3 items", what))
	}
	out := [3]uint32{missing, missing, missing}
	for i := range items {
		v, err := U32Of(&items[i], what)
		if err != nil {
			return [3]uint32{}, err
		}
		out[i] = v
	}
	return out, nil
}

// Of constructs an Obj from an Arg (object or nil/null).
func Of(a *Arg, what string) (Obj, error) {
	if a == nil || a.Kind == ArgNull {
		return Obj{}, nil
	}
	if a.Kind == ArgMap {
		return Obj{fields: a.M}, nil
	}
	return Obj{}, failMsg(fmt.Sprintf("%s must be an object", what))
}

// OptEnum reads an optional enum string field through parse.
func OptEnum[T any](o Obj, k string, parse func(string) (T, bool)) (T, bool, error) {
	// Read the field if present, failing unless it is a string the subset knows.
	var zero T
	v := o.Get(k)
	if v == nil {
		return zero, false, nil
	}
	if v.Kind != ArgStr {
		return zero, false, failMsg(fmt.Sprintf("%s must be a string", k))
	}
	parsed, ok := parse(v.S)
	if !ok {
		return zero, false, failMsg(fmt.Sprintf("%s %q is not in the subset", k, v.S))
	}
	return parsed, true, nil
}

// Enumeration reads an enum string field through parse, returning def when absent.
func Enumeration[T any](o Obj, k string, def T, parse func(string) (T, bool)) (T, error) {
	parsed, ok, err := OptEnum(o, k, parse)
	if err != nil || !ok {
		return def, err
	}
	return parsed, nil
}

// WebGPU subset enum types.
type (
	// FormatName is a WebGPU texture format name; canvas formats use TextureFormat
	// instead.
	FormatName string
	// TextureViewDimension is a texture view's dimension name.
	TextureViewDimension string
	// TextureAspect is a texture view's aspect name.
	TextureAspect string
	// AddressMode is a sampler's address mode name.
	AddressMode string
	// FilterMode is a sampler's filter mode name.
	FilterMode string
	// MipmapFilterMode is a sampler's mipmap filter mode name.
	MipmapFilterMode string
	// CompareFunction is a comparison function name.
	CompareFunction string
	// BufferBindingType is a buffer binding type name.
	BufferBindingType string
	// SamplerBindingType is a sampler binding type name.
	SamplerBindingType string
	// TextureSampleType is a texture sample type name.
	TextureSampleType string
	// VertexFormat is a vertex attribute format name.
	VertexFormat string
	// VertexStepMode is a vertex buffer step mode name.
	VertexStepMode string
	// PrimitiveTopology is a primitive topology name.
	PrimitiveTopology string
	// IndexFormat is an index format name.
	IndexFormat string
	// FrontFace is a front face winding name.
	FrontFace string
	// CullMode is a cull mode name.
	CullMode string
	// BlendFactor is a blend factor name.
	BlendFactor string
	// BlendOperation is a blend operation name.
	BlendOperation string
	// StoreOp is a store operation name.
	StoreOp string
)

func makeSet[T ~string](vals ...T) map[string]T {
	m := make(map[string]T, len(vals))
	for _, v := range vals {
		m[string(v)] = v
	}
	return m
}

func inSet[T ~string](s string, allowed map[string]T) (T, bool) {
	v, ok := allowed[s]
	return v, ok
}

var (
	textureFormatSet = makeSet[FormatName](
		"rgba8unorm", "rgba8unorm-srgb", "bgra8unorm", "r8unorm",
		"rgba16float", "depth24plus", "depth32float",
	)
	viewDimSet        = makeSet[TextureViewDimension]("2d", "2d-array", "cube")
	aspectSet         = makeSet[TextureAspect]("all", "depth-only")
	addressSet        = makeSet[AddressMode]("clamp-to-edge", "repeat", "mirror-repeat")
	filterSet         = makeSet[FilterMode]("nearest", "linear")
	mipmapFilterSet   = makeSet[MipmapFilterMode]("nearest", "linear")
	compareSet        = makeSet[CompareFunction]("never", "less", "equal", "less-equal", "greater", "not-equal", "greater-equal", "always")
	bufferBindingSet  = makeSet[BufferBindingType]("uniform", "storage", "read-only-storage")
	samplerBindingSet = makeSet[SamplerBindingType]("filtering", "non-filtering", "comparison")
	sampleTypeSet     = makeSet[TextureSampleType]("float", "unfilterable-float", "depth", "sint", "uint")
	vertexFormatSet   = makeSet[VertexFormat](
		"uint8", "uint8x2", "uint8x4", "sint8", "sint8x2", "sint8x4",
		"unorm8", "unorm8x2", "unorm8x4", "snorm8", "snorm8x2", "snorm8x4",
		"uint16", "uint16x2", "uint16x4", "sint16", "sint16x2", "sint16x4",
		"unorm16", "unorm16x2", "unorm16x4", "snorm16", "snorm16x2", "snorm16x4",
		"float16", "float16x2", "float16x4",
		"float32", "float32x2", "float32x3", "float32x4",
		"uint32", "uint32x2", "uint32x3", "uint32x4",
		"sint32", "sint32x2", "sint32x3", "sint32x4",
		"unorm10-10-10-2", "unorm8x4-bgra",
	)
	stepModeSet    = makeSet[VertexStepMode]("vertex", "instance")
	topologySet    = makeSet[PrimitiveTopology]("point-list", "line-list", "line-strip", "triangle-list", "triangle-strip")
	indexFormatSet = makeSet[IndexFormat]("uint16", "uint32")
	frontFaceSet   = makeSet[FrontFace]("ccw", "cw")
	cullModeSet    = makeSet[CullMode]("none", "front", "back")
	blendFactorSet = makeSet[BlendFactor](
		"zero", "one", "src", "one-minus-src", "src-alpha", "one-minus-src-alpha",
		"dst", "one-minus-dst", "dst-alpha", "one-minus-dst-alpha",
		"src-alpha-saturated", "constant", "one-minus-constant",
	)
	blendOpSet = makeSet[BlendOperation]("add", "subtract", "reverse-subtract", "min", "max")
	storeOpSet = makeSet[StoreOp]("store", "discard")
)

// ParseTextureFormat parses a subset texture format name.
func ParseTextureFormat(s string) (FormatName, bool) { return inSet(s, textureFormatSet) }

// ParseViewDimension parses a subset texture view dimension name.
func ParseViewDimension(s string) (TextureViewDimension, bool) { return inSet(s, viewDimSet) }

// ParseCompare parses a WebGPU compare function name.
func ParseCompare(s string) (CompareFunction, bool) { return inSet(s, compareSet) }

// ParseVertexFormat parses a subset vertex format name.
func ParseVertexFormat(s string) (VertexFormat, bool) { return inSet(s, vertexFormatSet) }

// ParseIndexFormat parses an index buffer format name.
func ParseIndexFormat(s string) (IndexFormat, bool) { return inSet(s, indexFormatSet) }

// ParseLoadOp parses a loadOp string, returning true for "clear" and false for "load".
func ParseLoadOp(s string) (bool, bool) {
	switch s {
	case "clear":
		return true, true
	case "load":
		return false, true
	default:
		return false, false
	}
}

// ParseStoreOp parses a storeOp string.
func ParseStoreOp(s string) (StoreOp, bool) { return inSet(s, storeOpSet) }

// ParseView parses a TextureViewDescriptor from a descriptor Obj.
func ParseView(d Obj) (TextureViewDescriptor, error) {
	// Parse optional format, dimension, and aspect enums.
	format, hasFormat, err := OptEnum(d, "format", ParseTextureFormat)
	if err != nil {
		return TextureViewDescriptor{}, err
	}
	dim, hasDim, err := OptEnum(d, "dimension", ParseViewDimension)
	if err != nil {
		return TextureViewDescriptor{}, err
	}
	aspect, err := Enumeration(d, "aspect", TextureAspect("all"), func(s string) (TextureAspect, bool) {
		return inSet(s, aspectSet)
	})
	if err != nil {
		return TextureViewDescriptor{}, err
	}

	// Parse the mip level bounds.
	baseMip, err := d.U32("baseMipLevel", 0)
	if err != nil {
		return TextureViewDescriptor{}, err
	}
	mipCount, err := d.OptU32("mipLevelCount")
	if err != nil {
		return TextureViewDescriptor{}, err
	}

	// Parse the array layer bounds and build the descriptor.
	baseLayer, err := d.U32("baseArrayLayer", 0)
	if err != nil {
		return TextureViewDescriptor{}, err
	}
	layerCount, err := d.OptU32("arrayLayerCount")
	if err != nil {
		return TextureViewDescriptor{}, err
	}
	return TextureViewDescriptor{
		Format:          format,
		HasFormat:       hasFormat,
		Dimension:       dim,
		HasDimension:    hasDim,
		Aspect:          aspect,
		BaseMipLevel:    baseMip,
		MipLevelCount:   mipCount,
		BaseArrayLayer:  baseLayer,
		ArrayLayerCount: layerCount,
	}, nil
}

// ParseSampler parses a SamplerDescriptor from a descriptor Obj.
func ParseSampler(d Obj) (SamplerDescriptor, error) {
	// Parse addressing and filtering modes.
	anisotropy, err := d.U32("maxAnisotropy", 1)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	addr := func(s string) (AddressMode, bool) { return inSet(s, addressSet) }
	filt := func(s string) (FilterMode, bool) { return inSet(s, filterSet) }
	mipFilt := func(s string) (MipmapFilterMode, bool) { return inSet(s, mipmapFilterSet) }

	// Parse the address modes of the three axes.
	u, err := Enumeration(d, "addressModeU", AddressMode("clamp-to-edge"), addr)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	v, err := Enumeration(d, "addressModeV", AddressMode("clamp-to-edge"), addr)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	w, err := Enumeration(d, "addressModeW", AddressMode("clamp-to-edge"), addr)
	if err != nil {
		return SamplerDescriptor{}, err
	}

	// Parse the magnification, minification and mipmap filters.
	mag, err := Enumeration(d, "magFilter", FilterMode("nearest"), filt)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	minF, err := Enumeration(d, "minFilter", FilterMode("nearest"), filt)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	mip, err := Enumeration(d, "mipmapFilter", MipmapFilterMode("nearest"), mipFilt)
	if err != nil {
		return SamplerDescriptor{}, err
	}

	// Parse LOD clamps and optional comparison function.
	lodMin, err := d.F64("lodMinClamp", 0.0)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	lodMax, err := d.F64("lodMaxClamp", defaultLodMaxClamp)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	cmp, hasCmp, err := OptEnum(d, "compare", ParseCompare)
	if err != nil {
		return SamplerDescriptor{}, err
	}
	if anisotropy > maxU16 {
		anisotropy = maxU16
	}
	return SamplerDescriptor{
		AddressModeU:    u,
		AddressModeV:    v,
		AddressModeW:    w,
		MagFilter:       mag,
		MinFilter:       minF,
		MipmapFilter:    mip,
		LodMinClamp:     float32(lodMin),
		LodMaxClamp:     float32(lodMax),
		Compare:         cmp,
		HasCompare:      hasCmp,
		AnisotropyClamp: uint16(anisotropy),
	}, nil
}

// ParseLayoutEntry parses a BindGroupLayoutEntry from a descriptor Obj.
func ParseLayoutEntry(e Obj) (BindGroupLayoutEntry, error) {
	// Validate shader stage visibility and reject unsupported texture kinds.
	vis, err := e.U32("visibility", 0)
	if err != nil {
		return BindGroupLayoutEntry{}, err
	}
	if vis > maxShaderStageBits {
		return BindGroupLayoutEntry{}, failMsg(fmt.Sprintf("visibility %d is not in the subset", vis))
	}
	if e.Has("storageTexture") || e.Has("externalTexture") {
		return BindGroupLayoutEntry{}, failMsg("storage and external textures are not in the subset")
	}
	entry := BindGroupLayoutEntry{Visibility: vis}

	// Parse the resource binding sub-descriptor (buffer, sampler, or texture).
	if b, err := e.ObjField("buffer"); err != nil {
		return BindGroupLayoutEntry{}, err
	} else if b != nil {
		minSize, err := b.U64("minBindingSize", 0)
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		bufType, err := Enumeration(*b, "type", BufferBindingType("uniform"), func(s string) (BufferBindingType, bool) {
			return inSet(s, bufferBindingSet)
		})
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		dyn, err := b.Bool("hasDynamicOffset", false)
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		entry.Kind = "buffer"
		entry.BufferType = bufType
		entry.HasDynamicOffset = dyn
		entry.MinBindingSize = minSize
	} else if s, err := e.ObjField("sampler"); err != nil {
		return BindGroupLayoutEntry{}, err
	} else if s != nil {
		sampType, err := Enumeration(*s, "type", SamplerBindingType("filtering"), func(str string) (SamplerBindingType, bool) {
			return inSet(str, samplerBindingSet)
		})
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		entry.Kind = "sampler"
		entry.SamplerType = sampType
	} else if t, err := e.ObjField("texture"); err != nil {
		return BindGroupLayoutEntry{}, err
	} else if t != nil {
		sampType, err := Enumeration(*t, "sampleType", TextureSampleType("float"), func(str string) (TextureSampleType, bool) {
			return inSet(str, sampleTypeSet)
		})
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		dim, err := Enumeration(*t, "viewDimension", TextureViewDimension("2d"), ParseViewDimension)
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		ms, err := t.Bool("multisampled", false)
		if err != nil {
			return BindGroupLayoutEntry{}, err
		}
		entry.Kind = "texture"
		entry.SampleType = sampType
		entry.ViewDimension = dim
		entry.Multisampled = ms
	} else {
		return BindGroupLayoutEntry{}, failMsg("a bind group layout entry needs buffer, sampler or texture")
	}

	// Parse the binding index and return the entry.
	binding, err := e.U32("binding", 0)
	if err != nil {
		return BindGroupLayoutEntry{}, err
	}
	entry.Binding = binding
	return entry, nil
}

// ParseVertexBuffer parses a VertexBufferLayout from a descriptor Obj.
func ParseVertexBuffer(b Obj) (VertexBufferLayout, error) {
	// Parse each vertex attribute entry.
	rawAttrs, err := b.List("attributes")
	if err != nil {
		return VertexBufferLayout{}, err
	}
	attrs := make([]VertexAttribute, 0, len(rawAttrs))
	for i := range rawAttrs {
		a, err := Of(&rawAttrs[i], "an attribute")
		if err != nil {
			return VertexBufferLayout{}, err
		}
		format, err := Enumeration(a, "format", VertexFormat("float32"), ParseVertexFormat)
		if err != nil {
			return VertexBufferLayout{}, err
		}
		offset, err := a.U64("offset", 0)
		if err != nil {
			return VertexBufferLayout{}, err
		}
		loc, err := a.U32("shaderLocation", 0)
		if err != nil {
			return VertexBufferLayout{}, err
		}
		attrs = append(attrs, VertexAttribute{Format: format, Offset: offset, ShaderLocation: loc})
	}

	// Parse stride and step mode.
	stride, err := b.U64("arrayStride", 0)
	if err != nil {
		return VertexBufferLayout{}, err
	}
	step, err := Enumeration(b, "stepMode", VertexStepMode("vertex"), func(s string) (VertexStepMode, bool) {
		return inSet(s, stepModeSet)
	})
	if err != nil {
		return VertexBufferLayout{}, err
	}
	return VertexBufferLayout{ArrayStride: stride, StepMode: step, Attributes: attrs}, nil
}

// ParsePrimitive parses a PrimitiveState from a descriptor Obj.
func ParsePrimitive(p Obj) (PrimitiveState, error) {
	// Reject unclippedDepth, which the subset leaves out.
	unclipped, err := p.Bool("unclippedDepth", false)
	if err != nil {
		return PrimitiveState{}, err
	}
	if unclipped {
		return PrimitiveState{}, failMsg("unclippedDepth is not in the subset")
	}

	// Parse the topology and strip index format.
	topo, err := Enumeration(p, "topology", PrimitiveTopology("triangle-list"), func(s string) (PrimitiveTopology, bool) {
		return inSet(s, topologySet)
	})
	if err != nil {
		return PrimitiveState{}, err
	}
	strip, hasStrip, err := OptEnum(p, "stripIndexFormat", ParseIndexFormat)
	if err != nil {
		return PrimitiveState{}, err
	}

	// Parse the winding and culling and build the state.
	ff, err := Enumeration(p, "frontFace", FrontFace("ccw"), func(s string) (FrontFace, bool) {
		return inSet(s, frontFaceSet)
	})
	if err != nil {
		return PrimitiveState{}, err
	}
	cull, err := Enumeration(p, "cullMode", CullMode("none"), func(s string) (CullMode, bool) {
		return inSet(s, cullModeSet)
	})
	if err != nil {
		return PrimitiveState{}, err
	}
	return PrimitiveState{
		Topology:         topo,
		StripIndexFormat: strip,
		HasStripFormat:   hasStrip,
		FrontFace:        ff,
		CullMode:         cull,
		HasCullMode:      cull != "none",
	}, nil
}

// ParseDepthStencil parses a DepthStencilState from a descriptor Obj.
func ParseDepthStencil(d Obj) (DepthStencilState, error) {
	// Parse depth format, write enable, and comparison function.
	format, err := Enumeration(d, "format", FormatName("depth24plus"), ParseTextureFormat)
	if err != nil {
		return DepthStencilState{}, err
	}
	var writeEnabled *bool
	if d.Get("depthWriteEnabled") != nil {
		b, err := d.Bool("depthWriteEnabled", false)
		if err != nil {
			return DepthStencilState{}, err
		}
		writeEnabled = &b
	}
	cmp, hasCmp, err := OptEnum(d, "depthCompare", ParseCompare)
	if err != nil {
		return DepthStencilState{}, err
	}

	// Parse depth bias parameters.
	var bias int32
	if v := d.Get("depthBias"); v != nil {
		if v.Kind == ArgNum && math.Trunc(v.N) == v.N && v.N >= minI32 && v.N <= maxI32 {
			bias = int32(v.N)
		} else {
			return DepthStencilState{}, failMsg("depthBias must be an integer")
		}
	}
	slope, err := d.F64("depthBiasSlopeScale", 0)
	if err != nil {
		return DepthStencilState{}, err
	}
	clamp, err := d.F64("depthBiasClamp", 0)
	if err != nil {
		return DepthStencilState{}, err
	}
	return DepthStencilState{
		Format:              format,
		DepthWriteEnabled:   writeEnabled,
		DepthCompare:        cmp,
		HasDepthCompare:     hasCmp,
		DepthBias:           bias,
		DepthBiasSlopeScale: float32(slope),
		DepthBiasClamp:      float32(clamp),
	}, nil
}

func parseBlendComponent(c Obj) (BlendComponent, error) {
	// Parse the source factor.
	factor := func(s string) (BlendFactor, bool) { return inSet(s, blendFactorSet) }
	op := func(s string) (BlendOperation, bool) { return inSet(s, blendOpSet) }
	src, err := Enumeration(c, "srcFactor", BlendFactor("one"), factor)
	if err != nil {
		return BlendComponent{}, err
	}

	// Parse the destination factor and the blend operation.
	dst, err := Enumeration(c, "dstFactor", BlendFactor("zero"), factor)
	if err != nil {
		return BlendComponent{}, err
	}
	operation, err := Enumeration(c, "operation", BlendOperation("add"), op)
	if err != nil {
		return BlendComponent{}, err
	}
	return BlendComponent{SrcFactor: src, DstFactor: dst, Operation: operation}, nil
}

// ParseColorTarget parses a ColorTargetState from a descriptor Obj.
func ParseColorTarget(t Obj) (ColorTargetState, error) {
	// Parse optional blend state for color and alpha channels.
	var blend *BlendState
	if b, err := t.ObjField("blend"); err != nil {
		return ColorTargetState{}, err
	} else if b != nil {
		cObj, err := Of(b.Get("color"), "color")
		if err != nil {
			return ColorTargetState{}, err
		}
		aObj, err := Of(b.Get("alpha"), "alpha")
		if err != nil {
			return ColorTargetState{}, err
		}
		cComp, err := parseBlendComponent(cObj)
		if err != nil {
			return ColorTargetState{}, err
		}
		aComp, err := parseBlendComponent(aObj)
		if err != nil {
			return ColorTargetState{}, err
		}
		blend = &BlendState{Color: cComp, Alpha: aComp}
	}

	// Validate writeMask and format.
	mask, err := t.U32("writeMask", defaultWriteMask)
	if err != nil {
		return ColorTargetState{}, err
	}
	if mask > defaultWriteMask {
		return ColorTargetState{}, failMsg(fmt.Sprintf("writeMask %d is not a color write mask", mask))
	}
	format, err := Enumeration(t, "format", FormatName("rgba8unorm"), ParseTextureFormat)
	if err != nil {
		return ColorTargetState{}, err
	}
	return ColorTargetState{Format: format, Blend: blend, WriteMask: mask}, nil
}

// ParseMultisample parses a MultisampleState from a descriptor Obj.
func ParseMultisample(m Obj) (MultisampleState, error) {
	// Parse sample count, mask, and alpha-to-coverage flag.
	count, err := m.U32("count", 1)
	if err != nil {
		return MultisampleState{}, err
	}
	mask, err := m.U64("mask", defaultSampleMask)
	if err != nil {
		return MultisampleState{}, err
	}
	atc, err := m.Bool("alphaToCoverageEnabled", false)
	if err != nil {
		return MultisampleState{}, err
	}
	return MultisampleState{Count: count, Mask: mask, AlphaToCoverageEnabled: atc}, nil
}

// ParseColor parses an RGBA clearValue from a null, 4-element list, or {r, g, b, a} object.
func ParseColor(a *Arg) (Color, error) {
	// Handle absent/null, 4-element array, or {r, g, b, a} dictionary.
	if a == nil || a.Kind == ArgNull {
		return Color{}, nil
	}
	if a.Kind == ArgList && len(a.L) == 4 {
		var c [4]float64
		for i := range 4 {
			v, err := Num(&a.L[i], "clearValue")
			if err != nil {
				return Color{}, err
			}
			c[i] = v
		}
		return Color{R: c[0], G: c[1], B: c[2], A: c[3]}, nil
	}
	if a.Kind == ArgMap {
		o, err := Of(a, "clearValue")
		if err != nil {
			return Color{}, err
		}
		keys := [4]string{"r", "g", "b", "a"}
		var c [4]float64
		for i, k := range keys {
			v, err := Num(o.Get(k), "clearValue")
			if err != nil {
				return Color{}, err
			}
			c[i] = v
		}
		return Color{R: c[0], G: c[1], B: c[2], A: c[3]}, nil
	}
	return Color{}, failMsg("clearValue must be 4 numbers")
}
