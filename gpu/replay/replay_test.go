package replay

import (
	"strings"
	"testing"
)

type fakeScope struct{ err *ReplayError }

func (s *fakeScope) Pop() *ReplayError { return s.err }

type fakeBuffer struct {
	size      uint64
	destroyed bool
}

func (b *fakeBuffer) Size() uint64 { return b.size }
func (b *fakeBuffer) Destroy()     { b.destroyed = true }

type fakeTexture struct{ destroyed bool }

func (t *fakeTexture) CreateView(_ Obj) TextureView { return struct{}{} }
func (t *fakeTexture) Destroy()                     { t.destroyed = true }

type fakePipeline struct{}

func (p *fakePipeline) GetBindGroupLayout(_ uint32) BindGroupLayout { return struct{}{} }

type fakePass struct {
	log *[]string
}

func (p *fakePass) SetPipeline(_ RenderPipeline) { *p.log = append(*p.log, "setPipeline") }
func (p *fakePass) SetBindGroup(_ uint32, _ BindGroup, _ []uint32) {
	*p.log = append(*p.log, "setBindGroup")
}
func (p *fakePass) SetVertexBuffer(_ uint32, _ Buffer, _, _ uint64) {
	*p.log = append(*p.log, "setVertexBuffer")
}
func (p *fakePass) SetIndexBuffer(_ Buffer, _ string, _, _ uint64) {
	*p.log = append(*p.log, "setIndexBuffer")
}
func (p *fakePass) SetViewport(_, _, _, _, _, _ float32) { *p.log = append(*p.log, "setViewport") }
func (p *fakePass) SetScissorRect(_, _, _, _ uint32)     { *p.log = append(*p.log, "setScissorRect") }
func (p *fakePass) Draw(_, _, _, _ uint32)               { *p.log = append(*p.log, "draw") }
func (p *fakePass) DrawIndexed(_, _ uint32, _ int32, _, _ uint32) {
	*p.log = append(*p.log, "drawIndexed")
}
func (p *fakePass) End() { *p.log = append(*p.log, "end") }

type fakeEncoder struct{ log *[]string }

func (e *fakeEncoder) CopyBufferToBuffer(_ Buffer, _ uint64, _ Buffer, _, _ uint64) {
	*e.log = append(*e.log, "copyB2B")
}
func (e *fakeEncoder) CopyBufferToTexture(_ Buffer, _ TexelCopyBufferLayout, _ TexelCopyTextureInfo, _ Extent3D) {
	*e.log = append(*e.log, "copyB2T")
}
func (e *fakeEncoder) CopyTextureToTexture(_, _ TexelCopyTextureInfo, _ Extent3D) {
	*e.log = append(*e.log, "copyT2T")
}
func (e *fakeEncoder) BeginRenderPass(_ RenderPassDesc) RenderPass {
	*e.log = append(*e.log, "beginPass")
	return &fakePass{log: e.log}
}
func (e *fakeEncoder) Finish() any { return "cmd" }

type fakeDevice struct {
	log       []string
	scopeErrs map[ErrorKind]*ReplayError
}

func (d *fakeDevice) PushErrorScope(k ErrorKind) ErrorScope {
	return &fakeScope{err: d.scopeErrs[k]}
}
func (d *fakeDevice) CreateBuffer(size uint64, _ uint32) Buffer { return &fakeBuffer{size: size} }
func (d *fakeDevice) CreateTexture(_ Extent3D, _ string, _, _, _ uint32) Texture {
	return &fakeTexture{}
}
func (d *fakeDevice) CreateSampler(_ Obj) Sampler                             { return struct{}{} }
func (d *fakeDevice) CreateShaderModule(_ string) ShaderModule                { return struct{}{} }
func (d *fakeDevice) CreateBindGroupLayout(_ Obj) BindGroupLayout             { return struct{}{} }
func (d *fakeDevice) CreatePipelineLayout(_ []BindGroupLayout) PipelineLayout { return struct{}{} }
func (d *fakeDevice) CreateRenderPipeline(_ Obj, _ PipelineLayout, _, _ ShaderModule) RenderPipeline {
	return &fakePipeline{}
}
func (d *fakeDevice) CreateBindGroup(_ BindGroupLayout, _ []BindGroupEntry) BindGroup {
	return struct{}{}
}
func (d *fakeDevice) CreateCommandEncoder() CommandEncoder { return &fakeEncoder{log: &d.log} }

type fakeQueue struct {
	writes  int
	submits int
}

func (q *fakeQueue) WriteBuffer(_ Buffer, _ uint64, _ []byte) { q.writes++ }
func (q *fakeQueue) WriteTexture(_ TexelCopyTextureInfo, _ []byte, _ TexelCopyBufferLayout, _ Extent3D) {
	q.writes++
}
func (q *fakeQueue) Submit(_ any) { q.submits++ }

func TestReplayRenderPassAndSubmitUpdatesCanvasVersion(t *testing.T) {
	// Replay a full canvas draw batch and verify canvas version and fresh flags update.
	dev := &fakeDevice{scopeErrs: map[ErrorKind]*ReplayError{}}
	q := &fakeQueue{}
	g := New(dev, q)
	g.SetCanvasSize("main", 640, 480)

	ops := []Arg{
		ListArg(StrArg("context"), NumArg(1), StrArg("main"), StrArg("bgra8unorm"), StrArg("premultiplied")),
		ListArg(StrArg("view"), NumArg(2), NumArg(1), MapArg(map[string]Arg{})),
		ListArg(StrArg("buffer"), NumArg(3), NumArg(512), NumArg(1)),
		ListArg(StrArg("writeBuffer"), NumArg(3), NumArg(0), NumArg(0), NumArg(4)),
		ListArg(StrArg("shader"), NumArg(4), StrArg("@vertex fn vs() {}")),
		ListArg(StrArg("renderPipeline"), NumArg(5), MapArg(map[string]Arg{
			"layout": StrArg("auto"),
			"vertex": MapArg(map[string]Arg{"module": NumArg(4)}),
		})),
		ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{
				"view":   NumArg(2),
				"loadOp": StrArg("load"),
			})),
		})),
		ListArg(StrArg("setPipeline"), NumArg(5)),
		ListArg(StrArg("setVertexBuffer"), NumArg(0), NumArg(3), NumArg(0), NumArg(-1)),
		ListArg(StrArg("draw"), NumArg(3), NumArg(1), NumArg(0), NumArg(0)),
		ListArg(StrArg("end")),
		ListArg(StrArg("submit")),
	}
	if err := g.Replay(ops, []byte{1, 2, 3, 4}); err != nil {
		t.Fatalf("Replay failed: %v", err)
	}
	if q.writes != 1 || q.submits != 1 {
		t.Fatalf("writes=%d submits=%d", q.writes, q.submits)
	}
	c := g.Canvas("main")
	if c == nil || c.Version != 1 || c.Fresh {
		t.Fatalf("unexpected canvas state: %+v", c)
	}
}

func TestReplayValidationRules(t *testing.T) {
	// Verify alignment, canvas-only, and byte-range checks return ErrorProgram diagnostics.
	dev := &fakeDevice{scopeErrs: map[ErrorKind]*ReplayError{}}
	q := &fakeQueue{}
	g := New(dev, q)

	// 1. Out-of-bounds writeBuffer bytes.
	err := g.Replay([]Arg{
		ListArg(StrArg("buffer"), NumArg(1), NumArg(16), NumArg(1)),
		ListArg(StrArg("writeBuffer"), NumArg(1), NumArg(0), NumArg(2), NumArg(10)),
	}, []byte{1, 2, 3})
	if err == nil || !strings.Contains(err.Error(), "bytes outside the batch") {
		t.Fatalf("expected bytes outside batch error, got %v", err)
	}

	// 2. Canvas texture cannot be bound in a bind group.
	err = g.Replay([]Arg{
		ListArg(StrArg("context"), NumArg(2), StrArg("c"), StrArg("rgba8unorm"), StrArg("opaque")),
		ListArg(StrArg("view"), NumArg(3), NumArg(2), MapArg(map[string]Arg{})),
		ListArg(StrArg("bindGroupLayout"), NumArg(4), MapArg(map[string]Arg{})),
		ListArg(StrArg("bindGroup"), NumArg(5), MapArg(map[string]Arg{
			"layout": NumArg(4),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding":  NumArg(0),
				"resource": MapArg(map[string]Arg{"view": NumArg(3)}),
			})),
		})),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), canvasOnlyErr) {
		t.Fatalf("expected canvas-only error, got %v", err)
	}

	// 3. Unaligned buffer binding offset fails.
	err = g.Replay([]Arg{
		ListArg(StrArg("bindGroup"), NumArg(6), MapArg(map[string]Arg{
			"layout": NumArg(4),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding": NumArg(0),
				"resource": MapArg(map[string]Arg{
					"buffer": NumArg(1),
					"offset": NumArg(128),
				}),
			})),
		})),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "not a multiple of 256") {
		t.Fatalf("expected alignment error, got %v", err)
	}
}
