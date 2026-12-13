package replay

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

// New creates a Gpu replay engine bound to device and queue.
func New(device Device, queue Queue) *Gpu {
	return &Gpu{
		Device:  device,
		Queue:   queue,
		res:     make(map[uint32]*resource),
		stopped: make(map[string]struct{}),
	}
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
