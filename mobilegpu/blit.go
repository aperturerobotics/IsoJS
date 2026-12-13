package mobilegpu

import (
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Blit caches per-device-generation resources and per-format render pipelines
// for drawing a canvas texture into a surface texture of another size or format.
type Blit struct {
	hasMade   bool
	gen       uint64
	layout    wgpu.BindGroupLayout
	sampler   wgpu.Sampler
	module    wgpu.ShaderModule
	pipelines map[wgpu.TextureFormat]wgpu.RenderPipeline
}

// Draw encodes a full-screen triangle blit from from into to.
func (b *Blit) Draw(dev *Dev, encoder wgpu.CommandEncoder, from, to wgpu.Texture, format wgpu.TextureFormat) {
	// Make the resources of this device generation on first use or after a device
	// change.
	if !b.hasMade || b.gen != dev.Generation {
		b.layout = dev.Device.CreateBindGroupLayout([]wgpu.BindGroupLayoutEntry{
			{Binding: 0, Visibility: wgpu.ShaderStageFragment, Kind: "texture"},
			{Binding: 1, Visibility: wgpu.ShaderStageFragment, Kind: "sampler"},
		})
		b.sampler = dev.Device.CreateSampler(wgpu.SamplerDescriptor{
			MagFilter: "linear",
			MinFilter: "linear",
		})
		b.module = dev.Device.CreateShaderModule(BlitShaderWGSL)
		b.gen = dev.Generation
		b.hasMade = true
		b.pipelines = make(map[wgpu.TextureFormat]wgpu.RenderPipeline)
	}

	// Find or make the render pipeline for the target format.
	pipeline, ok := b.pipelines[format]
	if !ok {
		pl := dev.Device.CreatePipelineLayout([]wgpu.BindGroupLayout{b.layout})
		var desc wgpu.RenderPipelineDescriptor
		desc.Label = "blit"
		desc.Layout = pl
		desc.Vertex.Module = b.module
		desc.Vertex.EntryPoint = "vs"
		desc.Fragment = &wgpu.FragmentState{
			Module:     b.module,
			EntryPoint: "fs",
			Targets:    []*wgpu.ColorTargetState{{Format: format}},
		}
		pipeline = dev.Device.CreateRenderPipeline(desc)
		b.pipelines[format] = pipeline
	}

	// Bind the source texture and the sampler.
	srcView := from.CreateView(wgpu.ViewDescriptor{})
	group := dev.Device.CreateBindGroup(b.layout, []wgpu.BindGroupEntry{
		{Binding: 0, View: srcView},
		{Binding: 1, Sampler: b.sampler},
	})

	// Draw one full-screen triangle into the target, clearing it first.
	dstView := to.CreateView(wgpu.ViewDescriptor{})
	pass := encoder.BeginRenderPass(wgpu.RenderPassDescriptor{
		Label: "blit",
		ColorAttachments: []*wgpu.ColorAttachment{
			{
				View: dstView,
				Ops:  wgpu.ColorOperations{Clear: true, ClearValue: wgpu.ColorTransparent, Store: wgpu.StoreOpStore},
			},
		},
	})
	pass.SetPipeline(pipeline)
	pass.SetBindGroup(0, group, nil)
	pass.Draw(0, 3, 0, 1)
	pass.End()
}
