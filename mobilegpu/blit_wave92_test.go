package mobilegpu

import (
	"testing"

	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

func BenchmarkBlitDrawHotFormat(b *testing.B) {
	dev := &Dev{Device: &mockDevice{}, Generation: 1}
	enc := dev.Device.CreateCommandEncoder()
	tex := &mockTex{size: wgpu.Extent3D{Width: 64, Height: 64}, format: wgpu.FormatBGRA8Unorm}
	var blit Blit
	blit.Draw(dev, enc, tex, tex, wgpu.FormatBGRA8Unorm)
	b.ReportAllocs()
	for b.Loop() {
		blit.Draw(dev, enc, tex, tex, wgpu.FormatBGRA8Unorm)
	}
}

// retainingDevice keeps the original bindings until submission.
type retainingDevice struct {
	mockDevice
	groups [][]wgpu.BindGroupEntry
}

// CreateBindGroup retains the input slice rather than copying it.
func (d *retainingDevice) CreateBindGroup(_ wgpu.BindGroupLayout, entries []wgpu.BindGroupEntry) wgpu.BindGroup {
	d.groups = append(d.groups, entries)
	return mockBG{}
}

// retainingEncoder defers attachment reads until submission.
type retainingEncoder struct {
	mockEncoder
	passes []wgpu.RenderPassDescriptor
}

// BeginRenderPass retains the descriptor and its attachments.
func (e *retainingEncoder) BeginRenderPass(desc wgpu.RenderPassDescriptor) wgpu.RenderPass {
	e.passes = append(e.passes, desc)
	return &mockPass{draws: e.draws}
}

// TestBlitDescriptorLifetime checks two draws before the encoder submits either.
func TestBlitDescriptorLifetime(t *testing.T) {
	d := &retainingDevice{}
	dev := &Dev{Device: d, Generation: 1}
	enc := &retainingEncoder{mockEncoder: mockEncoder{draws: &d.draws}}
	tex := &mockTex{}
	var b Blit
	for range 2 {
		b.Draw(dev, enc, tex, tex, wgpu.FormatBGRA8Unorm)
	}
	if d.groups[0][0].View == nil || d.groups[0][1].Sampler == nil || enc.passes[0].ColorAttachments[0].View == nil {
		t.Fatal("blit cleared a retained descriptor")
	}
	if &d.groups[0][0] == &d.groups[1][0] || enc.passes[0].ColorAttachments[0] == enc.passes[1].ColorAttachments[0] {
		t.Fatal("two draws share descriptor storage")
	}
}
