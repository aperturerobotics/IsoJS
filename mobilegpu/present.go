package mobilegpu

import (
	"errors"
	"slices"
	"sync"

	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Shown describes the outcome of presenting a Frame into an Attached surface.
type Shown uint8

const (
	// ShownYes is a frame that was presented.
	ShownYes Shown = iota
	// ShownTimeout is a surface that timed out giving a texture, to be tried
	// again.
	ShownTimeout
	// ShownHidden is a frame that was not presented because the surface is
	// unsized, hidden or lost with its device.
	ShownHidden
	// ShownOutdated is a surface whose configuration is outdated and was reset.
	ShownOutdated
)

// CompositeAlphaMode selects how a swapchain composites transparent pixels.
type CompositeAlphaMode uint8

const (
	// CompositeAlphaAuto lets the platform choose the alpha mode.
	CompositeAlphaAuto CompositeAlphaMode = iota
	// CompositeAlphaOpaque ignores alpha.
	CompositeAlphaOpaque
	// CompositeAlphaPreMultiplied composites with alpha premultiplied.
	CompositeAlphaPreMultiplied
	// CompositeAlphaPostMultiplied composites with alpha not premultiplied.
	CompositeAlphaPostMultiplied
	// CompositeAlphaInherit takes the alpha mode from the platform's native layer.
	CompositeAlphaInherit
)

// SurfaceTextureStatus classifies the result of acquiring the next swapchain texture.
type SurfaceTextureStatus uint8

const (
	// SurfaceTextureSuccess is a texture acquired.
	SurfaceTextureSuccess SurfaceTextureStatus = iota
	// SurfaceTextureSuboptimal is a texture acquired that no longer matches the
	// surface exactly.
	SurfaceTextureSuboptimal
	// SurfaceTextureTimeout is a texture not available in time.
	SurfaceTextureTimeout
	// SurfaceTextureOccluded is a surface that is not visible.
	SurfaceTextureOccluded
	// SurfaceTextureOutdated is a surface whose configuration is outdated.
	SurfaceTextureOutdated
	// SurfaceTextureLost is a surface that was lost.
	SurfaceTextureLost
	// SurfaceTextureValidation is a surface whose texture failed validation.
	SurfaceTextureValidation
)

// SurfaceUsageFlags is a bitmask of swapchain texture usages.
type SurfaceUsageFlags uint32

const (
	// SurfaceUsageRenderAttachment is the usage as a render attachment.
	SurfaceUsageRenderAttachment SurfaceUsageFlags = 1 << iota
	// SurfaceUsageCopyDst is the usage as a copy destination.
	SurfaceUsageCopyDst
)

// SurfaceCapabilities describes formats, alpha modes, and usages a surface supports.
type SurfaceCapabilities struct {
	// Formats lists the texture formats the surface supports.
	Formats []wgpu.TextureFormat
	// AlphaModes lists the alpha modes the surface supports.
	AlphaModes []CompositeAlphaMode
	// Usages is the set of texture usages the surface supports.
	Usages SurfaceUsageFlags
}

// SurfaceBackend abstracts the underlying GPU swapchain created from a GpuSurface.
type SurfaceBackend interface {
	// Capabilities returns what the surface supports.
	Capabilities() SurfaceCapabilities
	// Configure configures the swapchain.
	Configure(cfg SurfaceConfig)
	// GetCurrentTexture acquires the next texture and reports the status of the
	// acquisition.
	GetCurrentTexture() (SurfaceTextureStatus, *SurfaceTexture)
	// Present presents an acquired texture.
	Present(target *SurfaceTexture)
	// Close releases the swapchain.
	Close()
}

// SurfaceFactory creates a SurfaceBackend for a native GpuSurface.
type SurfaceFactory interface {
	// CreateSurface creates the backend for a native surface.
	CreateSurface(native *GpuSurface) (SurfaceBackend, error)
}

// DeviceProvider supplies the currently active Dev generation.
type DeviceProvider interface {
	// Current returns the active device generation, or nil when none exists.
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

var (
	errSurfaceNoFormat    = errors.New("the surface takes no format")
	opaqueAlphaOrder      = [...]CompositeAlphaMode{CompositeAlphaOpaque, CompositeAlphaInherit, CompositeAlphaAuto}
	translucentAlphaOrder = [...]CompositeAlphaMode{CompositeAlphaPreMultiplied, CompositeAlphaPostMultiplied, CompositeAlphaInherit, CompositeAlphaAuto}
)

func selectAlphaMode(modes []CompositeAlphaMode, alpha gpu.AlphaMode) CompositeAlphaMode {
	want := translucentAlphaOrder[:]
	if alpha == gpu.AlphaOpaque {
		want = opaqueAlphaOrder[:]
	}
	for _, w := range want {
		if slices.Contains(modes, w) {
			return w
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
	// Limit the size so its long side fits the device's largest texture, keeping
	// the aspect ratio.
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
	for _, pref := range [3]wgpu.TextureFormat{dev.Format, wgpu.FormatBGRA8Unorm, wgpu.FormatRGBA8Unorm} {
		if pref != "" && slices.Contains(caps.Formats, pref) {
			chosen = pref
			found = true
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
		return SurfaceConfig{}, errSurfaceNoFormat
	}

	// Add copy destination usage when the surface supports it, and build the
	// configuration.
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
