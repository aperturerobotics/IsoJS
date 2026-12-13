package gpu

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Host-side WebGPU batch validation limits.
const (
	// MaxOps is the most ops in a batch.
	MaxOps = 20_000
	// MaxBytes is the most bytes in a batch's payload.
	MaxBytes = 4 * 1024 * 1024
	// MaxPasses is the most render passes in a frame.
	MaxPasses = 16
	// MaxDraws is the most draws in a frame.
	MaxDraws = 10_000
	// MaxHandles is the most handles alive at once.
	MaxHandles = 4096
	// MaxResources is the most bytes all live buffers and textures take together.
	MaxResources = 256.0 * 1024.0 * 1024.0
	// MaxShader is the largest shader source, in bytes.
	MaxShader = 256.0 * 1024.0
	// MaxBuffer is the largest buffer, in bytes.
	MaxBuffer = 64.0 * 1024.0 * 1024.0
	// MaxDimension is the largest texture width or height.
	MaxDimension = 4096.0
	// MaxLayers is the most layers a texture has.
	MaxLayers = 256.0

	maxWriteMask = 15.0
	twoPow32     = 4_294_967_296.0
)

type flagBit struct {
	name string
	bit  int32
}

var (
	textureFormats = map[string]float64{
		"rgba8unorm":      4.0,
		"rgba8unorm-srgb": 4.0,
		"bgra8unorm":      4.0,
		"r8unorm":         1.0,
		"rgba16float":     8.0,
		"depth24plus":     4.0,
		"depth32float":    4.0,
	}
	textureFormatNames = []string{
		"rgba8unorm", "rgba8unorm-srgb", "bgra8unorm",
		"r8unorm", "rgba16float", "depth24plus", "depth32float",
	}
	colorFormats = []string{
		"rgba8unorm", "rgba8unorm-srgb", "bgra8unorm", "r8unorm", "rgba16float",
	}
	depthFormats  = []string{"depth24plus", "depth32float"}
	vertexFormats = []string{
		"uint8x2", "uint8x4", "sint8x2", "sint8x4",
		"unorm8x2", "unorm8x4", "snorm8x2", "snorm8x4",
		"uint16x2", "uint16x4", "sint16x2", "sint16x4",
		"unorm16x2", "unorm16x4", "snorm16x2", "snorm16x4",
		"float16x2", "float16x4",
		"float32", "float32x2", "float32x3", "float32x4",
		"uint32", "uint32x2", "uint32x3", "uint32x4",
		"sint32", "sint32x2", "sint32x3", "sint32x4",
	}
	compareNames = []string{
		"never", "less", "equal", "less-equal",
		"greater", "not-equal", "greater-equal", "always",
	}
	blendFactors = []string{
		"zero", "one", "src", "one-minus-src",
		"src-alpha", "one-minus-src-alpha", "dst", "one-minus-dst",
		"dst-alpha", "one-minus-dst-alpha", "src-alpha-saturated",
		"constant", "one-minus-constant",
	}
	bufferUsageFlags = []flagBit{
		{"COPY_SRC", 4}, {"COPY_DST", 8}, {"INDEX", 16},
		{"VERTEX", 32}, {"UNIFORM", 64}, {"STORAGE", 128},
	}
	textureUsageFlags = []flagBit{
		{"COPY_SRC", 1}, {"COPY_DST", 2},
		{"TEXTURE_BINDING", 4}, {"RENDER_ATTACHMENT", 16},
	}
	stageFlags = []flagBit{{"VERTEX", 1}, {"FRAGMENT", 2}}

	opArity = map[string]int{
		"end": 0, "submit": 0,
		"destroy": 1, "pass": 1, "setPipeline": 1, "error": 1,
		"sampler": 2, "shader": 2, "bindGroupLayout": 2, "pipelineLayout": 2,
		"renderPipeline": 2, "bindGroup": 2,
		"buffer": 3, "view": 3, "autoLayout": 3, "setBindGroup": 3,
		"context": 4, "writeBuffer": 4, "setVertexBuffer": 4, "setIndexBuffer": 4,
		"setScissorRect": 4, "draw": 4,
		"copyBufferToBuffer": 5, "drawIndexed": 5,
		"setViewport":          6,
		"copyTextureToTexture": 7,
		"texture":              8, "writeTexture": 8, "copyBufferToTexture": 8,
	}

	inPassOps = map[string]bool{
		"setPipeline": true, "setBindGroup": true,
		"setVertexBuffer": true, "setIndexBuffer": true,
		"setViewport": true, "setScissorRect": true,
		"draw": true, "drawIndexed": true, "end": true,
	}
)

type handleKind uint8

const (
	kindContext handleKind = iota
	kindBuffer
	kindTexture
	kindView
	kindSampler
	kindShader
	kindBindGroupLayout
	kindPipelineLayout
	kindRenderPipeline
	kindBindGroup
)

// String returns the kind's name for messages.
func (k handleKind) String() string {
	names := [...]string{
		"context", "buffer", "texture", "view", "sampler",
		"shader", "bindGroupLayout", "pipelineLayout", "renderPipeline", "bindGroup",
	}
	return names[k]
}

type handleEntry struct {
	kind      handleKind
	bytes     float64
	texture   float64
	key       string
	hasKey    bool
	destroyed bool
}

type invalidErr struct {
	msg     string
	missing float64
	isMiss  bool
}

// Error returns the validation message.
func (e *invalidErr) Error() string { return e.msg }

func checkFail(msg string) error {
	return &invalidErr{msg: msg}
}

// Failed describes why a batch failed host validation.
type Failed struct {
	// Stale is true when the batch referenced a handle from before a device loss.
	Stale bool
	// Message is the human-readable validation error when Stale is false.
	Message string
	// OpIndex is the failing op index (or len(ops) for an unclosed pass), or -1 for batch-level limits.
	OpIndex int
}

// Error implements the error interface.
func (f *Failed) Error() string {
	if f.Stale {
		return "stale handle from before device loss"
	}
	return f.Message
}

type valPath struct {
	parent *valPath
	op     string
	argIdx int
	text   string
	field  string
	index  int
	kind   uint8 // 0=arg, 1=text, 2=field, 3=index
}

func argPath(op string, i int) valPath { return valPath{op: op, argIdx: i, kind: 0} }
func textPath(t string) valPath        { return valPath{text: t, kind: 1} }
func (p valPath) fld(f string) valPath { return valPath{parent: &p, field: f, kind: 2} }
func (p valPath) idx(i int) valPath    { return valPath{parent: &p, index: i, kind: 3} }

// String returns the path in words for validation messages, such as the argument
// or field it points at.
func (p valPath) String() string {
	switch p.kind {
	case 0:
		return fmt.Sprintf("%q argument %d", p.op, p.argIdx)
	case 1:
		return p.text
	case 2:
		return p.parent.String() + "." + p.field
	case 3:
		return fmt.Sprintf("%s[%d]", p.parent.String(), p.index)
	default:
		return ""
	}
}

func fmtNum(n float64) string {
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func isFinite(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0)
}

func isNullArg(v *Arg) bool {
	return v != nil && v.Kind == ArgNull
}

func checkWhole(v *Arg, p valPath) (float64, error) {
	if v != nil && v.Kind == ArgNum && isFinite(v.N) && math.Trunc(v.N) == v.N && v.N >= 0 {
		return v.N, nil
	}
	return 0, checkFail(fmt.Sprintf("%s must be a whole number", p))
}

func checkWholeOrAll(v *Arg, p valPath) (float64, error) {
	if v != nil && v.Kind == ArgNum && (v.N == -1 || (isFinite(v.N) && math.Trunc(v.N) == v.N && v.N >= 0)) {
		return v.N, nil
	}
	return 0, checkFail(fmt.Sprintf("%s must be a whole number or -1", p))
}

func checkInteger(v *Arg, p valPath) (float64, error) {
	if v != nil && v.Kind == ArgNum && isFinite(v.N) && math.Trunc(v.N) == v.N {
		return v.N, nil
	}
	return 0, checkFail(fmt.Sprintf("%s must be an integer", p))
}

func checkFinite(v *Arg, p valPath) (float64, error) {
	if v != nil && v.Kind == ArgNum && isFinite(v.N) {
		return v.N, nil
	}
	return 0, checkFail(fmt.Sprintf("%s must be a finite number", p))
}

func checkBool(v *Arg, p valPath) (bool, error) {
	if v != nil && v.Kind == ArgBool {
		return v.B, nil
	}
	return false, checkFail(fmt.Sprintf("%s must be true or false", p))
}

func checkText(v *Arg, p valPath) (string, error) {
	if v != nil && v.Kind == ArgStr {
		return v.S, nil
	}
	return "", checkFail(fmt.Sprintf("%s must be a string", p))
}

func checkOneOf(v *Arg, options []string, p valPath) (string, error) {
	if v != nil && v.Kind == ArgStr {
		for _, opt := range options {
			if v.S == opt {
				return v.S, nil
			}
		}
	}
	return "", checkFail(fmt.Sprintf("%s must be one of %s", p, strings.Join(options, ", ")))
}

func checkSamples(v *Arg, p valPath) (float64, error) {
	if v != nil && v.Kind == ArgNum && (v.N == 1 || v.N == 4) {
		return v.N, nil
	}
	return 0, checkFail(fmt.Sprintf("%s must be one of 1, 4", p))
}

func checkList(v *Arg, p valPath, exactLen int) ([]Arg, error) {
	if v != nil && v.Kind == ArgList {
		if exactLen < 0 || len(v.L) == exactLen {
			return v.L, nil
		}
	}
	if exactLen < 0 {
		return nil, checkFail(fmt.Sprintf("%s must be a list", p))
	}
	return nil, checkFail(fmt.Sprintf("%s must be a list of %d", p, exactLen))
}

type rec struct {
	fields map[string]Arg
}

func (r rec) get(k string) *Arg {
	if v, ok := r.fields[k]; ok {
		return &v
	}
	return nil
}

func (r rec) has(k string) bool {
	return r.get(k) != nil
}

func checkRecord(v *Arg, p valPath) (rec, error) {
	if v != nil && v.Kind == ArgMap {
		return rec{fields: v.M}, nil
	}
	return rec{}, checkFail(fmt.Sprintf("%s must be an object", p))
}

func toInt32(n float64) int32 {
	rem := math.Mod(n, twoPow32)
	if rem < 0 {
		rem += twoPow32
	}
	return int32(uint32(rem))
}

func checkFlags(v *Arg, names []flagBit, p valPath) (float64, error) {
	// Combine allowed bitmask and validate integer value.
	var all int32
	for _, f := range names {
		all |= f.bit
	}
	if v != nil && v.Kind == ArgNum && isFinite(v.N) && math.Trunc(v.N) == v.N && v.N >= 0 && (toInt32(v.N)&^all) == 0 {
		return v.N, nil
	}
	parts := make([]string, len(names))
	for i, f := range names {
		parts[i] = f.name
	}
	return 0, checkFail(fmt.Sprintf("%s must combine %s", p, strings.Join(parts, ", ")))
}

func checkLimit(value, max float64, what valPath) (float64, error) {
	if value > max {
		return 0, checkFail(fmt.Sprintf("%s is over the limit of %s", what, fmtNum(max)))
	}
	return value, nil
}

func checkTriple(v *Arg, p valPath) error {
	// Validate a 3-element list of whole numbers.
	items, err := checkList(v, p, 3)
	if err != nil {
		return err
	}
	for i := range items {
		if _, err := checkWhole(&items[i], p.idx(i)); err != nil {
			return err
		}
	}
	return nil
}

func checkByteRange(offset, length float64, bytes int) error {
	if offset+length > float64(bytes) {
		return checkFail(fmt.Sprintf("bytes [%s, %s) are outside the batch's %d bytes", fmtNum(offset), fmtNum(offset+length), bytes))
	}
	return nil
}

func textureBytes(width, height, layers, texel, samples, mips float64) float64 {
	// Compute allocated bytes across mip levels using JavaScript's modulo-32 shift semantics.
	level := func(mip uint32) float64 {
		// Compute bytes for a single mip level clamped to at least 1x1.
		w := uint32(width) >> (mip & 31)
		if w < 1 {
			w = 1
		}
		h := uint32(height) >> (mip & 31)
		if h < 1 {
			h = 1
		}
		return float64(w) * float64(h) * layers * texel * samples
	}
	var period float64
	for mip := uint32(0); mip < 32; mip++ {
		period += level(mip)
	}
	full := math.Floor(mips / 32.0)
	rest := uint32(mips - full*32.0)
	var rem float64
	for mip := uint32(0); mip < rest; mip++ {
		rem += level(mip)
	}
	return full*period + rem
}
