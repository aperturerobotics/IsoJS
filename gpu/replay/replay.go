package replay

import (
	"fmt"
	"math"
)

type resKind uint8

const (
	resContext resKind = iota
	resBuffer
	resTexture
	resView
	resSampler
	resShader
	resBindGroupLayout
	resPipelineLayout
	resPipeline
	resBindGroup
)

type viewEntry struct {
	isCanvas    bool
	textureView TextureView
	canvasIdx   int
	desc        Obj
	madeGen     uint64
	madeView    TextureView
}

type resource struct {
	kind            resKind
	contextIdx      int
	buffer          Buffer
	texture         Texture
	view            *viewEntry
	sampler         Sampler
	shader          ShaderModule
	bindGroupLayout BindGroupLayout
	pipelineLayout  PipelineLayout
	pipeline        RenderPipeline
	bindGroup       BindGroup
}

// Canvas tracks a named render target surface managed by Gpu.
type Canvas struct {
	Key     string
	Width   uint32
	Height  uint32
	Format  string
	Alpha   AlphaMode
	Fresh   bool
	Version uint64
	madeGen uint64
	tex     Texture
}

func (c *Canvas) texture(dev Device) Texture {
	if c.Width == 0 || c.Height == 0 || c.Format == "" {
		return nil
	}
	if c.tex == nil {
		c.madeGen++
		c.tex = dev.CreateTexture(
			Extent3D{Width: c.Width, Height: c.Height, DepthOrArrayLayers: 1},
			c.Format,
			0, 1, 1,
		)
	}
	return c.tex
}

// Gpu manages GPU resources, canvases, and command batch replay for a run.
type Gpu struct {
	Device    Device
	Queue     Queue
	res       map[uint32]*resource
	canvases  []*Canvas
	stopped   map[string]struct{}
	submitted bool
	lastH     uint32
}

// New creates a Gpu replay engine bound to device and queue.
func New(device Device, queue Queue) *Gpu {
	return &Gpu{
		Device:  device,
		Queue:   queue,
		res:     make(map[uint32]*resource),
		stopped: make(map[string]struct{}),
	}
}

// SetCanvasSize configures the pixel dimensions for canvas key.
func (g *Gpu) SetCanvasSize(key string, width, height uint32) {
	c := g.target(key)
	if c.Width != width || c.Height != height {
		c.Width = width
		c.Height = height
		c.tex = nil
	}
}

// StopCanvas marks a canvas as stopped so passes targeting it are skipped.
func (g *Gpu) StopCanvas(key string) {
	g.stopped[key] = struct{}{}
}

// EndFrame marks all canvases fresh for the next frame.
func (g *Gpu) EndFrame() {
	for _, c := range g.canvases {
		c.Fresh = true
	}
}

// Canvas returns the canvas state for key, or nil if unknown.
func (g *Gpu) Canvas(key string) *Canvas {
	for _, c := range g.canvases {
		if c.Key == key {
			return c
		}
	}
	return nil
}

// LastHandle returns the most recently inserted resource handle.
func (g *Gpu) LastHandle() uint32 { return g.lastH }

func (g *Gpu) target(key string) *Canvas {
	for _, c := range g.canvases {
		if c.Key == key {
			return c
		}
	}
	c := &Canvas{Key: key, Fresh: true}
	g.canvases = append(g.canvases, c)
	return c
}

func (g *Gpu) canvasIndex(key string) int {
	for i, c := range g.canvases {
		if c.Key == key {
			return i
		}
	}
	return 0
}

type batchRun struct {
	encoder CommandEncoder
	written []int
}

func (r *batchRun) ensureEncoder(dev Device) CommandEncoder {
	if r.encoder == nil {
		r.encoder = dev.CreateCommandEncoder()
	}
	return r.encoder
}

func partsOf(op Arg) (string, []Arg, error) {
	if op.Kind != ArgList || len(op.List) == 0 || op.List[0].Kind != ArgStr {
		return "", nil, failMsg("an op is a list that starts with its name")
	}
	return op.List[0].Str, op.List[1:], nil
}

func argAt(args []Arg, idx int) *Arg {
	if idx < 0 || idx >= len(args) {
		return nil
	}
	return &args[idx]
}

func sliceData(bytes []byte, offset, length *Arg) ([]byte, error) {
	o, err := u64Of(offset, "byteOffset")
	if err != nil {
		return nil, err
	}
	n, err := u64Of(length, "byteLength")
	if err != nil {
		return nil, err
	}
	if o > uint64(len(bytes)) || n > uint64(len(bytes))-o {
		return nil, failMsg("bytes outside the batch")
	}
	return bytes[o : o+n], nil
}

// Replay executes a validated batch of GPU ops under validation, out-of-memory,
// and internal error scopes.
func (g *Gpu) Replay(ops []Arg, bytes []byte) error {
	// Push error scopes before replaying ops.
	validation := g.Device.PushErrorScope(ErrorValidation)
	memory := g.Device.PushErrorScope(ErrorOutOfMemory)
	internal := g.Device.PushErrorScope(ErrorInternal)

	var run batchRun
	var failed error
	i := 0
	for i < len(ops) {
		if err := g.execOp(ops, &i, bytes, &run); err != nil {
			failed = err
			break
		}
		i++
	}

	// Pop scopes in reverse order and prioritize validation > memory > internal.
	intErr := internal.Pop()
	memErr := memory.Pop()
	valErr := validation.Pop()
	if valErr != nil {
		return *valErr
	}
	if memErr != nil {
		return *memErr
	}
	if intErr != nil {
		return *intErr
	}
	if failed != nil {
		return ReplayError{
			Kind:    ErrorProgram,
			Message: fmt.Sprintf("gpu op %d: %s", i, failed.Error()),
		}
	}
	return nil
}

func (g *Gpu) getRes(h uint32) (*resource, error) {
	r, ok := g.res[h]
	if !ok {
		return nil, failMissing(h)
	}
	return r, nil
}

// getKind resolves a resource handle and validates that it matches kind.
func (g *Gpu) getKind(a *Arg, kind resKind, handleLabel, typeLabel string) (*resource, error) {
	// Look up the handle and enforce the expected resource kind (and canvas-only rule).
	h, err := handleOf(a, handleLabel)
	if err != nil {
		return nil, err
	}
	r, err := g.getRes(h)
	if err != nil {
		return nil, err
	}
	if kind == resTexture && r.kind == resContext {
		return nil, failMsg(canvasOnlyErr)
	}
	if r.kind != kind {
		return nil, failMsg(fmt.Sprintf("%d is not a %s", h, typeLabel))
	}
	return r, nil
}

func (g *Gpu) getBuffer(a *Arg) (Buffer, error) {
	r, err := g.getKind(a, resBuffer, "a buffer", "buffer")
	if err != nil {
		return nil, err
	}
	return r.buffer, nil
}

func (g *Gpu) getTexture(a *Arg) (Texture, error) {
	r, err := g.getKind(a, resTexture, "a texture", "texture")
	if err != nil {
		return nil, err
	}
	return r.texture, nil
}

func (g *Gpu) getShader(a *Arg) (ShaderModule, error) {
	r, err := g.getKind(a, resShader, "module", "shader module")
	if err != nil {
		return nil, err
	}
	return r.shader, nil
}

func (g *Gpu) getBindGroupLayout(a *Arg) (BindGroupLayout, error) {
	r, err := g.getKind(a, resBindGroupLayout, "a bind group layout", "bind group layout")
	if err != nil {
		return nil, err
	}
	return r.bindGroupLayout, nil
}

func (g *Gpu) getPipeline(a *Arg) (RenderPipeline, error) {
	r, err := g.getKind(a, resPipeline, "a pipeline", "render pipeline")
	if err != nil {
		return nil, err
	}
	return r.pipeline, nil
}

func (g *Gpu) copyTexture(a []Arg, at int) (TexelCopyTextureInfo, error) {
	tex, err := g.getTexture(argAt(a, at))
	if err != nil {
		return TexelCopyTextureInfo{}, err
	}
	mip, err := u32Of(argAt(a, at+1), "mipLevel")
	if err != nil {
		return TexelCopyTextureInfo{}, err
	}
	origin, err := tripleOf(argAt(a, at+2), "origin", 0)
	if err != nil {
		return TexelCopyTextureInfo{}, err
	}
	return TexelCopyTextureInfo{
		Texture:  tex,
		MipLevel: mip,
		Origin:   Origin3D{X: origin[0], Y: origin[1], Z: origin[2]},
	}, nil
}

func (g *Gpu) execOp(ops []Arg, i *int, bytes []byte, run *batchRun) error {
	// Dispatch a single top-level batch command.
	name, a, err := partsOf(ops[*i])
	if err != nil {
		return err
	}

	var made *resource
	switch name {
	case "context":
		made, err = g.opContext(a)
	case "buffer":
		made, err = g.opBuffer(a)
	case "texture":
		made, err = g.opTexture(a)
	case "view":
		made, err = g.opView(a)
	case "sampler":
		made, err = g.opSampler(a)
	case "shader":
		made, err = g.opShader(a)
	case "bindGroupLayout":
		made, err = g.opBindGroupLayout(a)
	case "pipelineLayout":
		made, err = g.opPipelineLayout(a)
	case "renderPipeline":
		made, err = g.opRenderPipeline(a)
	case "autoLayout":
		made, err = g.opAutoLayout(a)
	case "bindGroup":
		made, err = g.opBindGroup(a)
	case "destroy":
		return g.opDestroy(a)
	case "writeBuffer":
		return g.opWriteBuffer(a, bytes)
	case "writeTexture":
		return g.opWriteTexture(a, bytes)
	case "copyBufferToBuffer":
		return g.opCopyBufferToBuffer(a, run)
	case "copyBufferToTexture":
		return g.opCopyBufferToTexture(a, run)
	case "copyTextureToTexture":
		return g.opCopyTextureToTexture(a, run)
	case "pass":
		return g.opPass(ops, i, run)
	case "submit":
		return g.opSubmit(run)
	default:
		return failMsg(fmt.Sprintf("%q can't be replayed here", name))
	}
	if err != nil {
		return err
	}
	if made != nil {
		h, err := handleOf(argAt(a, 0), "the handle")
		if err != nil {
			return err
		}
		g.res[h] = made
		g.lastH = h
	}
	return nil
}

func (g *Gpu) opContext(a []Arg) (*resource, error) {
	k, f, al := argAt(a, 1), argAt(a, 2), argAt(a, 3)
	if k == nil || k.Kind != ArgStr || f == nil || f.Kind != ArgStr || al == nil || al.Kind != ArgStr {
		return nil, failMsg("a context op's shape")
	}
	t := g.target(k.Str)
	if f.Str == "bgra8unorm" {
		t.Format = "bgra8unorm"
	} else {
		t.Format = "rgba8unorm"
	}
	if al.Str == "premultiplied" {
		t.Alpha = AlphaPremultiplied
	} else {
		t.Alpha = AlphaOpaque
	}
	return &resource{kind: resContext, contextIdx: g.canvasIndex(k.Str)}, nil
}

func (g *Gpu) opBuffer(a []Arg) (*resource, error) {
	size, err := u64Of(argAt(a, 1), "size")
	if err != nil {
		return nil, err
	}
	usage, err := u32Of(argAt(a, 2), "usage")
	if err != nil {
		return nil, err
	}
	return &resource{kind: resBuffer, buffer: g.Device.CreateBuffer(size, usage)}, nil
}

func (g *Gpu) opTexture(a []Arg) (*resource, error) {
	fmtArg := argAt(a, 4)
	if fmtArg == nil || fmtArg.Kind != ArgStr || fmtArg.Str == "" {
		return nil, failMsg("a texture's format")
	}
	w, err := u32Of(argAt(a, 1), "width")
	if err != nil {
		return nil, err
	}
	h, err := u32Of(argAt(a, 2), "height")
	if err != nil {
		return nil, err
	}
	d, err := u32Of(argAt(a, 3), "depthOrArrayLayers")
	if err != nil {
		return nil, err
	}
	usage, err := u32Of(argAt(a, 5), "usage")
	if err != nil {
		return nil, err
	}
	mips, err := u32Of(argAt(a, 6), "mipLevelCount")
	if err != nil {
		return nil, err
	}
	samples, err := u32Of(argAt(a, 7), "sampleCount")
	if err != nil {
		return nil, err
	}
	tex := g.Device.CreateTexture(Extent3D{Width: w, Height: h, DepthOrArrayLayers: d}, fmtArg.Str, usage, mips, samples)
	return &resource{kind: resTexture, texture: tex}, nil
}

func (g *Gpu) opView(a []Arg) (*resource, error) {
	t, err := handleOf(argAt(a, 1), "texture")
	if err != nil {
		return nil, err
	}
	d, err := objOf(argAt(a, 2), "the descriptor")
	if err != nil {
		return nil, err
	}
	r, err := g.getRes(t)
	if err != nil {
		return nil, err
	}
	switch r.kind {
	case resTexture:
		return &resource{kind: resView, view: &viewEntry{textureView: r.texture.CreateView(d)}}, nil
	case resContext:
		return &resource{kind: resView, view: &viewEntry{isCanvas: true, canvasIdx: r.contextIdx, desc: d}}, nil
	default:
		return nil, failMsg(fmt.Sprintf("%d is not a texture", t))
	}
}

func (g *Gpu) opSampler(a []Arg) (*resource, error) {
	d, err := objOf(argAt(a, 1), "the descriptor")
	if err != nil {
		return nil, err
	}
	return &resource{kind: resSampler, sampler: g.Device.CreateSampler(d)}, nil
}

func (g *Gpu) opShader(a []Arg) (*resource, error) {
	code := argAt(a, 1)
	if code == nil || code.Kind != ArgStr {
		return nil, failMsg("a shader's code")
	}
	return &resource{kind: resShader, shader: g.Device.CreateShaderModule(code.Str)}, nil
}

func (g *Gpu) opBindGroupLayout(a []Arg) (*resource, error) {
	d, err := objOf(argAt(a, 1), "the descriptor")
	if err != nil {
		return nil, err
	}
	return &resource{kind: resBindGroupLayout, bindGroupLayout: g.Device.CreateBindGroupLayout(d)}, nil
}

func (g *Gpu) opPipelineLayout(a []Arg) (*resource, error) {
	items, err := listOf(argAt(a, 1), "bindGroupLayouts")
	if err != nil {
		return nil, err
	}
	layouts := make([]BindGroupLayout, len(items))
	for idx := range items {
		l, err := g.getBindGroupLayout(&items[idx])
		if err != nil {
			return nil, err
		}
		layouts[idx] = l
	}
	return &resource{kind: resPipelineLayout, pipelineLayout: g.Device.CreatePipelineLayout(layouts)}, nil
}

func (g *Gpu) opRenderPipeline(a []Arg) (*resource, error) {
	// Resolve optional pipeline layout, vertex shader, and optional fragment shader.
	d, err := objOf(argAt(a, 1), "the descriptor")
	if err != nil {
		return nil, err
	}
	var layout PipelineLayout
	if lArg := d.Get("layout"); lArg == nil || lArg.Kind != ArgStr || lArg.Str != "auto" {
		r, err := g.getKind(lArg, resPipelineLayout, "layout", "pipeline layout")
		if err != nil {
			return nil, err
		}
		layout = r.pipelineLayout
	}

	// Resolve vertex and optional fragment shader modules.
	vObj, err := objOf(d.Get("vertex"), "vertex")
	if err != nil {
		return nil, err
	}
	vShader, err := g.getShader(vObj.Get("module"))
	if err != nil {
		return nil, err
	}
	var fShader ShaderModule
	if fObj, err := d.Obj("fragment"); err != nil {
		return nil, err
	} else if fObj != nil {
		fShader, err = g.getShader(fObj.Get("module"))
		if err != nil {
			return nil, err
		}
	}
	return &resource{kind: resPipeline, pipeline: g.Device.CreateRenderPipeline(d, layout, vShader, fShader)}, nil
}

func (g *Gpu) opAutoLayout(a []Arg) (*resource, error) {
	p, err := g.getPipeline(argAt(a, 1))
	if err != nil {
		return nil, err
	}
	idx, err := u32Of(argAt(a, 2), "index")
	if err != nil {
		return nil, err
	}
	return &resource{kind: resBindGroupLayout, bindGroupLayout: p.GetBindGroupLayout(idx)}, nil
}

func (g *Gpu) opBindGroup(a []Arg) (*resource, error) {
	// Validate buffer alignment/size, sampler, or non-canvas texture view per entry.
	d, err := objOf(argAt(a, 1), "the descriptor")
	if err != nil {
		return nil, err
	}
	layout, err := g.getBindGroupLayout(d.Get("layout"))
	if err != nil {
		return nil, err
	}
	rawEntries, err := d.List("entries")
	if err != nil {
		return nil, err
	}
	entries := make([]BindGroupEntry, 0, len(rawEntries))
	for idx := range rawEntries {
		eObj, err := objOf(&rawEntries[idx], "an entry")
		if err != nil {
			return nil, err
		}
		rObj, err := objOf(eObj.Get("resource"), "resource")
		if err != nil {
			return nil, err
		}
		binding, err := eObj.U32("binding", 0)
		if err != nil {
			return nil, err
		}
		entry, err := g.resolveBindGroupEntry(binding, rObj)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return &resource{kind: resBindGroup, bindGroup: g.Device.CreateBindGroup(layout, entries)}, nil
}

func (g *Gpu) resolveBindGroupEntry(binding uint32, rObj Obj) (BindGroupEntry, error) {
	if rObj.Has("buffer") {
		offset, err := rObj.U64("offset", 0)
		if err != nil {
			return BindGroupEntry{}, err
		}
		if offset%Alignment != 0 {
			return BindGroupEntry{}, failMsg(fmt.Sprintf("a buffer binding's offset %d is not a multiple of %d", offset, Alignment))
		}
		var sizePtr *uint64
		if sArg := rObj.Get("size"); sArg != nil && !(sArg.Kind == ArgNum && sArg.Num == -1) {
			s, err := u64Of(sArg, "size")
			if err != nil {
				return BindGroupEntry{}, err
			}
			if s == 0 {
				return BindGroupEntry{}, failMsg("a buffer binding's size must be over 0")
			}
			sizePtr = &s
		}
		buf, err := g.getBuffer(rObj.Get("buffer"))
		if err != nil {
			return BindGroupEntry{}, err
		}
		return BindGroupEntry{
			Binding: binding,
			Buffer:  &BufferBinding{Buffer: buf, Offset: offset, Size: sizePtr},
		}, nil
	}
	if rObj.Has("sampler") {
		r, err := g.getKind(rObj.Get("sampler"), resSampler, "sampler", "sampler")
		if err != nil {
			return BindGroupEntry{}, err
		}
		return BindGroupEntry{Binding: binding, Sampler: r.sampler}, nil
	}
	r, err := g.getKind(rObj.Get("view"), resView, "view", "view")
	if err != nil {
		return BindGroupEntry{}, err
	}
	if r.view.isCanvas {
		return BindGroupEntry{}, failMsg(canvasOnlyErr)
	}
	return BindGroupEntry{Binding: binding, View: r.view.textureView}, nil
}

func (g *Gpu) opDestroy(a []Arg) error {
	h, err := handleOf(argAt(a, 0), "the handle")
	if err != nil {
		return err
	}
	if r, ok := g.res[h]; ok {
		delete(g.res, h)
		if r.kind == resBuffer {
			r.buffer.Destroy()
		} else if r.kind == resTexture {
			r.texture.Destroy()
		}
	}
	return nil
}

func (g *Gpu) opWriteBuffer(a []Arg, bytes []byte) error {
	buf, err := g.getBuffer(argAt(a, 0))
	if err != nil {
		return err
	}
	offset, err := u64Of(argAt(a, 1), "offset")
	if err != nil {
		return err
	}
	data, err := sliceData(bytes, argAt(a, 2), argAt(a, 3))
	if err != nil {
		return err
	}
	g.Queue.WriteBuffer(buf, offset, data)
	return nil
}

func (g *Gpu) opWriteTexture(a []Arg, bytes []byte) error {
	dst, err := g.copyTexture(a, 0)
	if err != nil {
		return err
	}
	data, err := sliceData(bytes, argAt(a, 3), argAt(a, 4))
	if err != nil {
		return err
	}
	bpr, err := optU32(argAt(a, 5), "bytesPerRow")
	if err != nil {
		return err
	}
	rpi, err := optU32(argAt(a, 6), "rowsPerImage")
	if err != nil {
		return err
	}
	ext, err := tripleOf(argAt(a, 7), "size", 1)
	if err != nil {
		return err
	}
	g.Queue.WriteTexture(dst, data, TexelCopyBufferLayout{BytesPerRow: bpr, RowsPerImage: rpi}, Extent3D{ext[0], ext[1], ext[2]})
	return nil
}

func (g *Gpu) opCopyBufferToBuffer(a []Arg, run *batchRun) error {
	src, err := g.getBuffer(argAt(a, 0))
	if err != nil {
		return err
	}
	srcOff, err := u64Of(argAt(a, 1), "sourceOffset")
	if err != nil {
		return err
	}
	dst, err := g.getBuffer(argAt(a, 2))
	if err != nil {
		return err
	}
	dstOff, err := u64Of(argAt(a, 3), "destinationOffset")
	if err != nil {
		return err
	}
	size, err := u64Of(argAt(a, 4), "size")
	if err != nil {
		return err
	}
	run.ensureEncoder(g.Device).CopyBufferToBuffer(src, srcOff, dst, dstOff, size)
	return nil
}

func (g *Gpu) opCopyBufferToTexture(a []Arg, run *batchRun) error {
	src, err := g.getBuffer(argAt(a, 0))
	if err != nil {
		return err
	}
	off, err := u64Of(argAt(a, 1), "offset")
	if err != nil {
		return err
	}
	bpr, err := optU32(argAt(a, 2), "bytesPerRow")
	if err != nil {
		return err
	}
	rpi, err := optU32(argAt(a, 3), "rowsPerImage")
	if err != nil {
		return err
	}
	dst, err := g.copyTexture(a, 4)
	if err != nil {
		return err
	}
	ext, err := tripleOf(argAt(a, 7), "size", 1)
	if err != nil {
		return err
	}
	run.ensureEncoder(g.Device).CopyBufferToTexture(src, TexelCopyBufferLayout{off, bpr, rpi}, dst, Extent3D{ext[0], ext[1], ext[2]})
	return nil
}

func (g *Gpu) opCopyTextureToTexture(a []Arg, run *batchRun) error {
	src, err := g.copyTexture(a, 0)
	if err != nil {
		return err
	}
	dst, err := g.copyTexture(a, 3)
	if err != nil {
		return err
	}
	ext, err := tripleOf(argAt(a, 6), "size", 1)
	if err != nil {
		return err
	}
	run.ensureEncoder(g.Device).CopyTextureToTexture(src, dst, Extent3D{ext[0], ext[1], ext[2]})
	return nil
}

func (g *Gpu) opSubmit(run *batchRun) error {
	var cmd any
	if run.encoder != nil {
		cmd = run.encoder.Finish()
		run.encoder = nil
	}
	g.Queue.Submit(cmd)
	g.submitted = true
	for _, cIdx := range run.written {
		g.canvases[cIdx].Version++
	}
	run.written = run.written[:0]
	return nil
}

func (g *Gpu) resolveAttachment(a *Arg, written *[]int) (TextureView, bool, error) {
	h, err := handleOf(a, "view")
	if err != nil {
		return nil, false, err
	}
	r, err := g.getRes(h)
	if err != nil {
		return nil, false, err
	}
	if r.kind != resView {
		return nil, false, failMsg(fmt.Sprintf("%d is not a texture view", h))
	}
	if !r.view.isCanvas {
		return r.view.textureView, true, nil
	}
	c := g.canvases[r.view.canvasIdx]
	if _, stopped := g.stopped[c.Key]; stopped {
		return nil, false, nil
	}
	tex := c.texture(g.Device)
	if tex == nil {
		return nil, false, nil
	}
	if r.view.madeView == nil || r.view.madeGen != c.madeGen {
		r.view.madeView = tex.CreateView(r.view.desc)
		r.view.madeGen = c.madeGen
	}
	*written = append(*written, r.view.canvasIdx)
	return r.view.madeView, true, nil
}

func parseLoadOp(s string) (bool, bool) {
	switch s {
	case "clear":
		return true, true
	case "load":
		return false, true
	default:
		return false, false
	}
}

func parseStoreOp(s string) (bool, bool) {
	switch s {
	case "store":
		return true, true
	case "discard":
		return false, true
	default:
		return false, false
	}
}

func parseColor(a *Arg) (ColorRGBA, error) {
	if a == nil || a.Kind == ArgNull {
		return ColorRGBA{}, nil
	}
	o, err := objOf(a, "clearValue")
	if err != nil {
		return ColorRGBA{}, err
	}
	r, err := o.F64("r", 0)
	if err != nil {
		return ColorRGBA{}, err
	}
	g, err := o.F64("g", 0)
	if err != nil {
		return ColorRGBA{}, err
	}
	b, err := o.F64("b", 0)
	if err != nil {
		return ColorRGBA{}, err
	}
	al, err := o.F64("a", 0)
	if err != nil {
		return ColorRGBA{}, err
	}
	return ColorRGBA{R: r, G: g, B: b, A: al}, nil
}

func (g *Gpu) opPass(ops []Arg, i *int, run *batchRun) error {
	// Parse color and depth attachments and skip the pass if any canvas is undrawable.
	_, a, err := partsOf(ops[*i])
	if err != nil {
		return err
	}
	d, err := objOf(argAt(a, 0), "the descriptor")
	if err != nil {
		return err
	}
	startWritten := len(run.written)
	desc, drawable, err := g.buildPassDesc(d, &run.written)
	if err != nil {
		return err
	}
	if !drawable {
		run.written = run.written[:startWritten]
		for {
			*i++
			if *i >= len(ops) {
				run.encoder = nil
				return nil
			}
			if name, _, err := partsOf(ops[*i]); err == nil && name == "end" {
				return nil
			}
		}
	}

	// Replay render-pass commands until "end".
	pass := run.ensureEncoder(g.Device).BeginRenderPass(desc)
	for {
		*i++
		if *i >= len(ops) {
			pass.End()
			run.encoder = nil
			run.written = run.written[:startWritten]
			return nil
		}
		name, args, err := partsOf(ops[*i])
		if err != nil {
			pass.End()
			return err
		}
		if name == "end" {
			break
		}
		if err := g.execPassCmd(pass, name, args); err != nil {
			pass.End()
			return err
		}
	}
	pass.End()
	for _, cIdx := range run.written[startWritten:] {
		g.canvases[cIdx].Fresh = false
	}
	return nil
}

func (g *Gpu) buildPassDesc(d Obj, written *[]int) (RenderPassDesc, bool, error) {
	// Resolve color attachments and check whether all canvases are drawable.
	rawColors, err := d.List("colorAttachments")
	if err != nil {
		return RenderPassDesc{}, false, err
	}
	drawable := true
	colors := make([]*RenderPassColorAttachment, 0, len(rawColors))
	for idx := range rawColors {
		if rawColors[idx].Kind == ArgNull {
			colors = append(colors, nil)
			continue
		}
		cObj, err := objOf(&rawColors[idx], "a color attachment")
		if err != nil {
			return RenderPassDesc{}, false, err
		}
		before := len(*written)
		view, ok, err := g.resolveAttachment(cObj.Get("view"), written)
		if err != nil {
			return RenderPassDesc{}, false, err
		}
		fresh := len(*written) > before && g.canvases[(*written)[before]].Fresh
		var resolveView TextureView
		if rArg := cObj.Get("resolveTarget"); rArg != nil && rArg.Kind != ArgNull {
			var rOK bool
			resolveView, rOK, err = g.resolveAttachment(rArg, written)
			if err != nil {
				return RenderPassDesc{}, false, err
			}
			drawable = drawable && rOK
		}
		clear, err := Enumeration(cObj, "loadOp", false, parseLoadOp)
		if err != nil {
			return RenderPassDesc{}, false, err
		}
		store, err := Enumeration(cObj, "storeOp", true, parseStoreOp)
		if err != nil {
			return RenderPassDesc{}, false, err
		}
		var clearVal ColorRGBA
		if clear {
			clearVal, err = parseColor(cObj.Get("clearValue"))
			if err != nil {
				return RenderPassDesc{}, false, err
			}
		} else if fresh {
			clear = true
		}
		drawable = drawable && ok
		colors = append(colors, &RenderPassColorAttachment{
			View:          view,
			ResolveTarget: resolveView,
			Clear:         clear,
			ClearValue:    clearVal,
			Store:         store,
		})
	}

	// Resolve optional depth-stencil attachment.
	var depth *RenderPassDepthAttachment
	if zObj, err := d.Obj("depthStencilAttachment"); err != nil {
		return RenderPassDesc{}, false, err
	} else if zObj != nil {
		view, ok, err := g.resolveAttachment(zObj.Get("view"), written)
		if err != nil {
			return RenderPassDesc{}, false, err
		}
		drawable = drawable && ok
		readOnly, err := zObj.Bool("depthReadOnly", false)
		if err != nil {
			return RenderPassDesc{}, false, err
		}
		hasLoad := zObj.Has("depthLoadOp")
		hasStore := zObj.Has("depthStoreOp")
		if readOnly && (hasLoad || hasStore) || (!readOnly && (!hasLoad || !hasStore)) {
			return RenderPassDesc{}, false, failMsg("a depth attachment needs its load and store ops, unless read-only")
		}
		var clear, store bool
		var clearVal float64
		if !readOnly {
			clear, err = Enumeration(*zObj, "depthLoadOp", false, parseLoadOp)
			if err != nil {
				return RenderPassDesc{}, false, err
			}
			store, err = Enumeration(*zObj, "depthStoreOp", true, parseStoreOp)
			if err != nil {
				return RenderPassDesc{}, false, err
			}
			if clear {
				clearVal, err = zObj.F64("depthClearValue", 0)
				if err != nil {
					return RenderPassDesc{}, false, err
				}
			}
		}
		depth = &RenderPassDepthAttachment{
			View:       view,
			ReadOnly:   readOnly,
			Clear:      clear,
			ClearValue: float32(clearVal),
			Store:      store,
		}
	}
	return RenderPassDesc{ColorAttachments: colors, DepthAttachment: depth}, drawable, nil
}

func (g *Gpu) execPassCmd(pass RenderPass, name string, a []Arg) error {
	// Dispatch one render-pass draw or state command.
	switch name {
	case "setPipeline":
		p, err := g.getPipeline(argAt(a, 0))
		if err != nil {
			return err
		}
		pass.SetPipeline(p)
		return nil
	case "setBindGroup":
		index, err := u32Of(argAt(a, 0), "index")
		if err != nil {
			return err
		}
		r, err := g.getKind(argAt(a, 1), resBindGroup, "a bind group", "bind group")
		if err != nil {
			return err
		}
		rawOffsets, err := listOf(argAt(a, 2), "dynamicOffsets")
		if err != nil {
			return err
		}
		offsets := make([]uint32, len(rawOffsets))
		for idx := range rawOffsets {
			v, err := u32Of(&rawOffsets[idx], "a dynamic offset")
			if err != nil {
				return err
			}
			if uint64(v)%Alignment != 0 {
				return failMsg(fmt.Sprintf("dynamic offset %d is not a multiple of %d", v, Alignment))
			}
			offsets[idx] = v
		}
		pass.SetBindGroup(index, r.bindGroup, offsets)
		return nil
	case "setVertexBuffer", "setIndexBuffer":
		return g.execSetBuffer(pass, name == "setVertexBuffer", a)
	case "setViewport":
		var v [6]float32
		for k := 0; k < 6; k++ {
			n, err := numOf(argAt(a, k), "a viewport value")
			if err != nil {
				return err
			}
			v[k] = float32(n)
		}
		pass.SetViewport(v[0], v[1], v[2], v[3], v[4], v[5])
		return nil
	case "setScissorRect":
		x, err := u32Of(argAt(a, 0), "x")
		if err != nil {
			return err
		}
		y, err := u32Of(argAt(a, 1), "y")
		if err != nil {
			return err
		}
		w, err := u32Of(argAt(a, 2), "width")
		if err != nil {
			return err
		}
		h, err := u32Of(argAt(a, 3), "height")
		if err != nil {
			return err
		}
		pass.SetScissorRect(x, y, w, h)
		return nil
	case "draw", "drawIndexed":
		return g.execDraw(pass, name == "drawIndexed", a)
	default:
		return failMsg(fmt.Sprintf("%q inside a render pass", name))
	}
}

func (g *Gpu) execSetBuffer(pass RenderPass, vertex bool, a []Arg) error {
	bufArg := argAt(a, 0)
	if vertex {
		bufArg = argAt(a, 1)
	}
	buf, err := g.getBuffer(bufArg)
	if err != nil {
		return err
	}
	offset, err := u64Of(argAt(a, 2), "offset")
	if err != nil {
		return err
	}
	whole := buf.Size()
	var size uint64
	if sArg := argAt(a, 3); sArg != nil && sArg.Kind == ArgNum && sArg.Num == -1 && offset <= whole {
		size = whole - offset
	} else {
		s, err := u64Of(sArg, "size")
		if err != nil {
			return err
		}
		if offset > whole || s > whole-offset {
			return failMsg(fmt.Sprintf("offset %d and size are outside the buffer's %d bytes", offset, whole))
		}
		size = s
	}
	if size == 0 {
		return nil
	}
	if vertex {
		slot, err := u32Of(argAt(a, 0), "slot")
		if err != nil {
			return err
		}
		pass.SetVertexBuffer(slot, buf, offset, size)
		return nil
	}
	fmtArg := argAt(a, 1)
	if fmtArg == nil || fmtArg.Kind != ArgStr || (fmtArg.Str != "uint16" && fmtArg.Str != "uint32") {
		return failMsg("an index format")
	}
	pass.SetIndexBuffer(buf, fmtArg.Str, offset, size)
	return nil
}

func (g *Gpu) execDraw(pass RenderPass, indexed bool, a []Arg) error {
	count, err := u32Of(argAt(a, 0), "count")
	if err != nil {
		return err
	}
	instances, err := u32Of(argAt(a, 1), "instanceCount")
	if err != nil {
		return err
	}
	first, err := u32Of(argAt(a, 2), "first")
	if err != nil {
		return err
	}
	firstInstIdx := 3
	if indexed {
		firstInstIdx = 4
	}
	firstInst, err := u32Of(argAt(a, firstInstIdx), "firstInstance")
	if err != nil {
		return err
	}
	if uint64(first)+uint64(count) > math.MaxUint32 || uint64(firstInst)+uint64(instances) > math.MaxUint32 {
		return failMsg("the draw's range is past 2^32")
	}
	if indexed {
		bArg := argAt(a, 3)
		if bArg == nil || bArg.Kind != ArgNum || bArg.Num < math.MinInt32 || bArg.Num > math.MaxInt32 {
			return failMsg("baseVertex is outside 32 bits")
		}
		pass.DrawIndexed(first, first+count, int32(bArg.Num), firstInst, firstInst+instances)
		return nil
	}
	pass.Draw(first, first+count, firstInst, firstInst+instances)
	return nil
}
