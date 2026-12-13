package gpu

import (
	"fmt"
	"strings"
	"sync"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// Shown reports the outcome of a single Attached.Present attempt.
type Shown uint8

const (
	// ShownYes means the frame was presented.
	ShownYes Shown = iota
	// ShownTimeout means acquiring the next surface texture timed out; the present
	// can be retried.
	ShownTimeout
	// ShownHidden means the surface is not shown now (not laid out, occluded, or
	// gone with a lost device); nothing was presented.
	ShownHidden
	// ShownOutdated means the surface no longer matches its window and was marked
	// for reconfiguring; the present can be retried.
	ShownOutdated
)

// CompositeAlphaMode describes how a native surface composites alpha.
type CompositeAlphaMode uint8

const (
	// AlphaModeAuto lets the platform choose how alpha composites.
	AlphaModeAuto CompositeAlphaMode = iota
	// AlphaModeOpaque ignores alpha and shows the surface opaque.
	AlphaModeOpaque
	// AlphaModePreMultiplied composites with color premultiplied by alpha.
	AlphaModePreMultiplied
	// AlphaModePostMultiplied composites with color not premultiplied by alpha.
	AlphaModePostMultiplied
	// AlphaModeInherit leaves alpha compositing to the host's own settings.
	AlphaModeInherit
)

// SurfaceStatus reports the result of acquiring a surface's next drawable texture.
type SurfaceStatus uint8

const (
	// SurfaceSuccess means the next texture was acquired.
	SurfaceSuccess SurfaceStatus = iota
	// SurfaceSuboptimal means the next texture was acquired, but the surface no
	// longer matches its window exactly.
	SurfaceSuboptimal
	// SurfaceTimeout means acquiring the next texture timed out.
	SurfaceTimeout
	// SurfaceOccluded means the surface is not visible.
	SurfaceOccluded
	// SurfaceOutdated means the surface no longer matches its window and must be
	// reconfigured.
	SurfaceOutdated
	// SurfaceLost means the surface was lost.
	SurfaceLost
	// SurfaceValidation means acquiring the next texture failed validation.
	SurfaceValidation
)

// SurfaceConfig describes a configured native swapchain surface.
type SurfaceConfig struct {
	// Width is the surface's width in pixels.
	Width uint32
	// Height is the surface's height in pixels.
	Height uint32
	// Format is the texture format of the surface.
	Format string
	// AlphaMode is how the surface composites alpha.
	AlphaMode CompositeAlphaMode
	// CopyDst says the surface's textures can be copied into.
	CopyDst bool
}

// PresentTexture represents a 2D GPU texture with size and format metadata.
type PresentTexture interface {
	// Width returns the texture's width in pixels.
	Width() uint32
	// Height returns the texture's height in pixels.
	Height() uint32
	// Format returns the texture's format.
	Format() string
}

// PresentEncoder records copy or blit commands for one presentation.
type PresentEncoder interface {
	// CopyTexture copies the region of src, width by height, into dst.
	CopyTexture(src, dst PresentTexture, width, height uint32)
	// BlitTexture draws src into dst with a pipeline made by CreateBlitPipeline
	// for format.
	BlitTexture(src, dst PresentTexture, format string, pipeline any)
	// Finish ends the recording and returns the command to submit.
	Finish() any
}

// PresentSurface is a driver-level swapchain surface bound to a GpuSurface.
type PresentSurface interface {
	// Capabilities returns the formats, alpha modes and usages the surface
	// supports.
	Capabilities() SurfaceCaps
	// Configure configures the surface's swapchain.
	Configure(cfg SurfaceConfig) error
	// GetCurrentTexture returns the next texture to draw into and the status of
	// acquiring it.
	GetCurrentTexture() (PresentTexture, SurfaceStatus)
	// Present shows tex, a texture from GetCurrentTexture.
	Present(tex PresentTexture)
}

// PresentDevice abstracts the active GPU device and queue used by presentation.
type PresentDevice interface {
	// MaxTextureDimension2D returns the largest width or height of a 2D texture
	// the device makes.
	MaxTextureDimension2D() uint32
	// CreateSurface creates a swapchain surface for native.
	CreateSurface(native *GpuSurface) (PresentSurface, error)
	// CreateBlitPipeline creates the pipeline that blits a texture into a target
	// of format.
	CreateBlitPipeline(format string) any
	// CreateEncoder starts recording a presentation.
	CreateEncoder() PresentEncoder
	// Submit submits cmd, a command from PresentEncoder.Finish.
	Submit(cmd any)
	// IsLost reports whether the device was lost.
	IsLost() bool
}

type madeSurface struct {
	surface    PresentSurface
	configured bool
	config     SurfaceConfig
	generation uint64
	reqW, reqH uint32
	alpha      basegpu.AlphaMode
}

func selectAlphaMode(modes []CompositeAlphaMode, alpha basegpu.AlphaMode) CompositeAlphaMode {
	// Rank the alpha modes best first, opaque ones for an opaque canvas, and
	// take the first the surface supports.
	var want []CompositeAlphaMode
	if alpha == basegpu.AlphaOpaque {
		want = []CompositeAlphaMode{AlphaModeOpaque, AlphaModeInherit, AlphaModeAuto}
	} else {
		want = []CompositeAlphaMode{AlphaModePreMultiplied, AlphaModePostMultiplied, AlphaModeInherit, AlphaModeAuto}
	}
	have := make(map[CompositeAlphaMode]struct{}, len(modes))
	for _, m := range modes {
		have[m] = struct{}{}
	}
	for _, m := range want {
		if _, ok := have[m]; ok {
			return m
		}
	}
	return AlphaModeAuto
}

func clampDimensions(width, height, maxDim uint32) (uint32, uint32) {
	// Treat a zero limit as one, and return the size unchanged if it already fits.
	if maxDim == 0 {
		maxDim = 1
	}
	longSide := width
	if height > longSide {
		longSide = height
	}
	if longSide <= maxDim {
		return width, height
	}
	fit := func(side uint32) uint32 {
		scaled := (uint64(side) * uint64(maxDim)) / uint64(longSide)
		if scaled < 1 {
			return 1
		}
		if scaled > uint64(maxDim) {
			return maxDim
		}
		return uint32(scaled)
	}
	return fit(width), fit(height)
}

func buildSurfaceConfig(caps SurfaceCaps, dev *Dev, width, height uint32, alpha basegpu.AlphaMode) (SurfaceConfig, error) {
	// Clamp oversized surfaces while preserving aspect ratio.
	w, h := clampDimensions(width, height, dev.Device.MaxTextureDimension2D())

	// Pick the canvas format, else an 8-bit non-sRGB format, else first available.
	format := ""
	supported := make(map[string]struct{}, len(caps.Formats))
	for _, f := range caps.Formats {
		supported[f] = struct{}{}
	}
	for _, pref := range []string{dev.Format, "bgra8unorm", "rgba8unorm"} {
		if _, ok := supported[pref]; pref != "" && ok {
			format = pref
			break
		}
	}
	if format == "" {
		for _, f := range caps.Formats {
			if !strings.HasSuffix(f, "-srgb") {
				format = f
				break
			}
		}
	}
	if format == "" && len(caps.Formats) > 0 {
		format = caps.Formats[0]
	}
	if format == "" {
		return SurfaceConfig{}, fmt.Errorf("the surface takes no format")
	}

	return SurfaceConfig{
		Width:     w,
		Height:    h,
		Format:    format,
		AlphaMode: selectAlphaMode(caps.AlphaModes, alpha),
		CopyDst:   caps.CopyDst,
	}, nil
}

type surfaceSlot struct {
	mu       sync.Mutex
	attached *Attached
}

type pendingAttach struct {
	surface *GpuSurface
	width   uint32
	height  uint32
}

type workItem struct {
	key       string
	slot      *surfaceSlot
	frame     Frame
	attaching *pendingAttach
}
