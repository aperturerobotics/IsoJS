package mobilegpu

import (
	"fmt"
	"sync"

	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Shown describes the outcome of presenting a Frame into an Attached surface.
type Shown uint8

const (
	ShownYes Shown = iota
	ShownTimeout
	ShownHidden
	ShownOutdated
)

// CompositeAlphaMode selects how a swapchain composites transparent pixels.
type CompositeAlphaMode uint8

const (
	CompositeAlphaAuto CompositeAlphaMode = iota
	CompositeAlphaOpaque
	CompositeAlphaPreMultiplied
	CompositeAlphaPostMultiplied
	CompositeAlphaInherit
)

// SurfaceTextureStatus classifies the result of acquiring the next swapchain texture.
type SurfaceTextureStatus uint8

const (
	SurfaceTextureSuccess SurfaceTextureStatus = iota
	SurfaceTextureSuboptimal
	SurfaceTextureTimeout
	SurfaceTextureOccluded
	SurfaceTextureOutdated
	SurfaceTextureLost
	SurfaceTextureValidation
)

// SurfaceUsageFlags is a bitmask of swapchain texture usages.
type SurfaceUsageFlags uint32

const (
	SurfaceUsageRenderAttachment SurfaceUsageFlags = 1 << iota
	SurfaceUsageCopyDst
)

// SurfaceCapabilities describes formats, alpha modes, and usages a surface supports.
type SurfaceCapabilities struct {
	Formats    []wgpu.TextureFormat
	AlphaModes []CompositeAlphaMode
	Usages     SurfaceUsageFlags
}

// SurfaceBackend abstracts the underlying GPU swapchain created from a GpuSurface.
type SurfaceBackend interface {
	Capabilities() SurfaceCapabilities
	Configure(cfg SurfaceConfig)
	GetCurrentTexture() (SurfaceTextureStatus, *SurfaceTexture)
	Present(target *SurfaceTexture)
	Close()
}

// SurfaceFactory creates a SurfaceBackend for a native GpuSurface.
type SurfaceFactory interface {
	CreateSurface(native *GpuSurface) (SurfaceBackend, error)
}

// DeviceProvider supplies the currently active Dev generation.
type DeviceProvider interface {
	Current() *Dev
}

type madeSurface struct {
	surface   SurfaceBackend
	hasConfig bool
	config    SurfaceConfig
	gen       uint64
	askedW    uint32
	askedH    uint32
	alpha     gpu.AlphaMode
}

func selectAlphaMode(modes []CompositeAlphaMode, alpha gpu.AlphaMode) CompositeAlphaMode {
	var want []CompositeAlphaMode
	if alpha == gpu.AlphaOpaque {
		want = []CompositeAlphaMode{CompositeAlphaOpaque, CompositeAlphaInherit, CompositeAlphaAuto}
	} else {
		want = []CompositeAlphaMode{CompositeAlphaPreMultiplied, CompositeAlphaPostMultiplied, CompositeAlphaInherit, CompositeAlphaAuto}
	}
	for _, w := range want {
		for _, m := range modes {
			if m == w {
				return w
			}
		}
	}
	return CompositeAlphaAuto
}

func configureSurface(
	surface SurfaceBackend,
	dev *Dev,
	width, height uint32,
	alpha gpu.AlphaMode,
) (SurfaceConfig, error) {
	caps := surface.Capabilities()
	maxDim := dev.MaxTextureDimension2D
	if maxDim < 1 {
		maxDim = 1
	}
	longSide := width
	if height > longSide {
		longSide = height
	}
	if longSide > maxDim {
		fit := func(side uint32) uint32 {
			v := (uint64(side) * uint64(maxDim)) / uint64(longSide)
			if v < 1 {
				return 1
			}
			if v > uint64(maxDim) {
				return maxDim
			}
			return uint32(v)
		}
		width = fit(width)
		height = fit(height)
	}

	// Pick the device format, then bgra8/rgba8, then any non-sRGB, then first supported.
	var chosen wgpu.TextureFormat
	found := false
	preferred := []wgpu.TextureFormat{dev.Format, wgpu.FormatBGRA8Unorm, wgpu.FormatRGBA8Unorm}
	for _, pref := range preferred {
		if pref == "" {
			continue
		}
		for _, f := range caps.Formats {
			if f == pref {
				chosen = f
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		for _, f := range caps.Formats {
			if !f.IsSRGB() {
				chosen = f
				found = true
				break
			}
		}
	}
	if !found && len(caps.Formats) > 0 {
		chosen = caps.Formats[0]
		found = true
	}
	if !found {
		return SurfaceConfig{}, fmt.Errorf("the surface takes no format")
	}

	usage := SurfaceUsageRenderAttachment
	if (caps.Usages & SurfaceUsageCopyDst) != 0 {
		usage |= SurfaceUsageCopyDst
	}
	return SurfaceConfig{
		Usage:                      usage,
		Format:                     chosen,
		Width:                      width,
		Height:                     height,
		AlphaMode:                  selectAlphaMode(caps.AlphaModes, alpha),
		DesiredMaximumFrameLatency: 2,
	}, nil
}

// BlitShaderWGSL is the full-screen triangle shader used when scaling or
// converting formats during surface presentation.
const BlitShaderWGSL = "@group(0) @binding(0) var canvas: texture_2d<f32>;\n" +
	"@group(0) @binding(1) var linear: sampler;\n" +
	"struct Out { @builtin(position) p: vec4f, @location(0) uv: vec2f }\n" +
	"@vertex fn vs(@builtin(vertex_index) i: u32) -> Out {\n" +
	"    let uv = vec2f(f32((i << 1u) & 2u), f32(i & 2u));\n" +
	"    return Out(vec4f(uv * vec2f(2.0, -2.0) + vec2f(-1.0, 1.0), 0.0, 1.0), uv);\n" +
	"}\n" +
	"@fragment fn fs(o: Out) -> @location(0) vec4f { return textureSample(canvas, linear, o.uv); }\n"

type surfaceSlot struct {
	mu       sync.Mutex
	attached *Attached
}

type pendingAttach struct {
	surface *GpuSurface
	width   uint32
	height  uint32
}

type presentWork struct {
	key       string
	slot      *surfaceSlot
	frame     Frame
	attaching *pendingAttach
}
