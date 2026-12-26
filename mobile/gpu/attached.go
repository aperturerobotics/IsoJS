package gpu

import (
	"errors"
	"fmt"
)

var (
	errSurfaceLost               = errors.New("the surface was lost")
	errSurfaceTextureUnavailable = errors.New("the surface's texture can't be had")
)

// Attached binds a GpuSurface to a target pixel size and lazily creates and
// configures its driver swapchain surface on presentation.
type Attached struct {
	native *GpuSurface
	width  uint32
	height uint32
	made   *madeSurface
}

// NewAttached creates an Attached surface at width x height physical pixels.
func NewAttached(native *GpuSurface, width, height uint32) *Attached {
	return &Attached{
		native: native,
		width:  width,
		height: height,
	}
}

// Resize updates the surface dimensions used from the next Present onward.
func (a *Attached) Resize(width, height uint32) {
	a.width = width
	a.height = height
}

// Present copies or blits frame into the attached surface, retrying once if
// the swapchain reports SurfaceOutdated.
func (a *Attached) Present(frame *Frame, blit *Blit) (Shown, error) {
	shown, err := a.tryPresent(frame, blit)
	if err == nil && shown == ShownOutdated {
		return a.tryPresent(frame, blit)
	}
	return shown, err
}

func (a *Attached) tryPresent(frame *Frame, blit *Blit) (Shown, error) {
	// Skip presentation when the view is not laid out yet.
	if a.width == 0 || a.height == 0 {
		return ShownHidden, nil
	}
	dev := frame.Dev
	if a.made == nil {
		surf, err := dev.Device.CreateSurface(a.native)
		if err != nil {
			return ShownHidden, fmt.Errorf("the surface can't be created: %w", err)
		}
		a.made = &madeSurface{surface: surf}
	}

	// Reconfigure whenever the device generation, requested size, or alpha changed.
	needConfig := !a.made.configured ||
		a.made.generation != dev.Generation ||
		a.made.reqW != a.width ||
		a.made.reqH != a.height ||
		a.made.alpha != frame.Alpha
	if needConfig {
		cfg, err := buildSurfaceConfig(a.made.surface.Capabilities(), dev, a.width, a.height, frame.Alpha)
		if err != nil {
			return ShownHidden, err
		}
		if err := a.made.surface.Configure(cfg); err != nil {
			if dev.Device.IsLost() {
				a.made = nil
				return ShownHidden, nil
			}
			return ShownHidden, fmt.Errorf("the surface can't be configured (%dx%d %s): %w", cfg.Width, cfg.Height, cfg.Format, err)
		}
		a.made.configured = true
		a.made.config = cfg
		a.made.generation = dev.Generation
		a.made.reqW = a.width
		a.made.reqH = a.height
		a.made.alpha = frame.Alpha
	}

	// Acquire the next swapchain texture and handle non-drawable states.
	target, status := a.made.surface.GetCurrentTexture()
	switch status {
	case SurfaceSuccess, SurfaceSuboptimal:
	case SurfaceTimeout:
		return ShownTimeout, nil
	case SurfaceOccluded:
		return ShownHidden, nil
	case SurfaceOutdated:
		a.made.configured = false
		return ShownOutdated, nil
	case SurfaceLost:
		a.made = nil
		return ShownHidden, errSurfaceLost
	case SurfaceValidation:
		if dev.Device.IsLost() {
			return ShownHidden, nil
		}
		return ShownHidden, errSurfaceTextureUnavailable
	}

	// Fast-path direct copy when size, format, and usage match; otherwise blit.
	enc := dev.Device.CreateEncoder()
	cfg := a.made.config
	sameSize := frame.Texture.Width() == cfg.Width && frame.Texture.Height() == cfg.Height
	if sameSize && cfg.Format == frame.Texture.Format() && cfg.CopyDst {
		enc.CopyTexture(frame.Texture, target, cfg.Width, cfg.Height)
	} else {
		blit.Draw(dev, enc, frame.Texture, target, cfg.Format)
	}
	dev.Device.Submit(enc.Finish())
	a.made.surface.Present(target)
	return ShownYes, nil
}
