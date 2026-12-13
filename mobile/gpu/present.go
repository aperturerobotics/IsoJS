package gpu

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// Shown reports the outcome of a single Attached.Present attempt.
type Shown uint8

const (
	ShownYes Shown = iota
	ShownTimeout
	ShownHidden
	ShownOutdated
)

// CompositeAlphaMode describes how a native surface composites alpha.
type CompositeAlphaMode uint8

const (
	AlphaModeAuto CompositeAlphaMode = iota
	AlphaModeOpaque
	AlphaModePreMultiplied
	AlphaModePostMultiplied
	AlphaModeInherit
)

// SurfaceStatus reports the result of acquiring a surface's next drawable texture.
type SurfaceStatus uint8

const (
	SurfaceSuccess SurfaceStatus = iota
	SurfaceSuboptimal
	SurfaceTimeout
	SurfaceOccluded
	SurfaceOutdated
	SurfaceLost
	SurfaceValidation
)

// SurfaceConfig describes a configured native swapchain surface.
type SurfaceConfig struct {
	Width     uint32
	Height    uint32
	Format    string
	AlphaMode CompositeAlphaMode
	CopyDst   bool
}

// PresentTexture represents a 2D GPU texture with size and format metadata.
type PresentTexture interface {
	Width() uint32
	Height() uint32
	Format() string
}

// PresentEncoder records copy or blit commands for one presentation.
type PresentEncoder interface {
	CopyTexture(src, dst PresentTexture, width, height uint32)
	BlitTexture(src, dst PresentTexture, format string, pipeline any)
	Finish() any
}

// PresentSurface is a driver-level swapchain surface bound to a GpuSurface.
type PresentSurface interface {
	Capabilities() SurfaceCaps
	Configure(cfg SurfaceConfig) error
	GetCurrentTexture() (PresentTexture, SurfaceStatus)
	Present(tex PresentTexture)
}

// PresentDevice abstracts the active GPU device and queue used by presentation.
type PresentDevice interface {
	MaxTextureDimension2D() uint32
	CreateSurface(native *GpuSurface) (PresentSurface, error)
	CreateBlitPipeline(format string) any
	CreateEncoder() PresentEncoder
	Submit(cmd any)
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
	var want []CompositeAlphaMode
	if alpha == basegpu.AlphaOpaque {
		want = []CompositeAlphaMode{AlphaModeOpaque, AlphaModeInherit, AlphaModeAuto}
	} else {
		want = []CompositeAlphaMode{AlphaModePreMultiplied, AlphaModePostMultiplied, AlphaModeInherit, AlphaModeAuto}
	}
	for _, m := range want {
		if slices.Contains(modes, m) {
			return m
		}
	}
	return AlphaModeAuto
}

func clampDimensions(width, height, maxDim uint32) (uint32, uint32) {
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
	for _, pref := range []string{dev.Format, "bgra8unorm", "rgba8unorm"} {
		if pref != "" && slices.Contains(caps.Formats, pref) {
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
