package mobilegpu

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

// Errors a presentation reports when the driver has no texture for it.
var (
	errSurfaceLost               = errors.New("the surface was lost")
	errSurfaceTextureUnavailable = errors.New("the surface's texture can't be had")
)

// popErrorScopes pops all three scopes and returns the most severe error:
// internal, then out of memory, then validation.
func popErrorScopes(intScope, memScope, valScope wgpu.ErrorScope) *wgpu.DeviceError {
	// Pop every scope before picking one, so none stays open.
	intErr := intScope.Pop()
	memErr := memScope.Pop()
	valErr := valScope.Pop()
	if intErr != nil {
		return intErr
	}
	if memErr != nil {
		return memErr
	}
	return valErr
}

// Attached holds a native GpuSurface attached to a canvas, lazily creating and
// configuring its swapchain on first presentation.
type Attached struct {
	native   *GpuSurface
	width    uint32
	height   uint32
	surface  *madeSurface
	provider DeviceProvider
}

// NewAttached creates an Attached surface at width x height physical pixels.
func NewAttached(native *GpuSurface, width, height uint32) *Attached {
	return &Attached{
		native: native,
		width:  width,
		height: height,
	}
}

// Resize updates the target physical pixel dimensions for subsequent presents.
func (a *Attached) Resize(width, height uint32) {
	a.width = width
	a.height = height
}

// Close releases any created swapchain surface.
func (a *Attached) Close() {
	if a.surface != nil {
		a.surface.surface.Close()
		a.surface = nil
	}
}

// Present copies or blits frame into the attached surface's next texture.
func (a *Attached) Present(frame *Frame, blit *Blit) (Shown, error) {
	// Push an error scope for each class of device error.
	dev := frame.Dev.Device
	validation := dev.PushErrorScope(wgpu.ErrorFilterValidation)
	memory := dev.PushErrorScope(wgpu.ErrorFilterOutOfMemory)
	internal := dev.PushErrorScope(wgpu.ErrorFilterInternal)

	// Present, retrying once when the surface reported outdated configuration.
	shown, err := a.tryPresent(frame, blit)
	if err == nil && shown == ShownOutdated {
		// Retry once when the surface reported outdated configuration.
		shown, err = a.tryPresent(frame, blit)
	}

	// Pop the scopes and fail with the most severe error, if any.
	if first := popErrorScopes(internal, memory, validation); first != nil {
		if a.surface != nil {
			a.surface.hasConfig = false
		}
		return ShownHidden, errors.New("the surface failed: " + first.Message)
	}
	return shown, err
}

func (a *Attached) isDeviceLost(dev *Dev) bool {
	if a.provider != nil {
		cur := a.provider.Current()
		if cur == nil || cur.Generation != dev.Generation {
			return true
		}
	}
	if dev.PollAlive != nil && !dev.PollAlive(false) {
		return true
	}
	return false
}

func (a *Attached) tryPresent(frame *Frame, blit *Blit) (Shown, error) {
	// Zero-sized surfaces are not laid out yet.
	if a.width == 0 || a.height == 0 {
		return ShownHidden, nil
	}
	dev := frame.Dev

	// Recreate the swapchain if it was configured on an older device generation.
	if a.surface != nil && a.surface.hasConfig && a.surface.gen != dev.Generation {
		a.surface.surface.Close()
		a.surface = nil
	}
	if a.surface == nil {
		sb, err := dev.Factory.CreateSurface(a.native)
		if err != nil {
			return ShownHidden, fmt.Errorf("the surface can't be used: %w", err)
		}
		a.surface = &madeSurface{surface: sb}
	}

	// Reconfigure only when generation, requested size, or alpha mode changed.
	configured := a.surface.hasConfig &&
		a.surface.gen == dev.Generation &&
		a.surface.askedW == a.width &&
		a.surface.askedH == a.height &&
		a.surface.alpha == frame.Alpha

	// Configure the swapchain under error scopes, closing the surface when the
	// device was lost.
	if !configured {
		cfg, err := configureSurface(a.surface.surface, dev, a.width, a.height, frame.Alpha)
		if err != nil {
			return ShownHidden, err
		}
		valScope := dev.Device.PushErrorScope(wgpu.ErrorFilterValidation)
		memScope := dev.Device.PushErrorScope(wgpu.ErrorFilterOutOfMemory)
		intScope := dev.Device.PushErrorScope(wgpu.ErrorFilterInternal)
		var unlock func()
		if dev.OnSubmitLock != nil {
			unlock = dev.OnSubmitLock()
		}
		a.surface.surface.Configure(cfg)
		if unlock != nil {
			unlock()
		}
		if cfgErr := popErrorScopes(intScope, memScope, valScope); cfgErr != nil {
			if a.isDeviceLost(dev) {
				a.surface.surface.Close()
				a.surface = nil
				return ShownHidden, nil
			}
			return ShownHidden, errors.New(
				"the surface can't be configured (" +
					strconv.FormatUint(uint64(cfg.Width), 10) + "x" +
					strconv.FormatUint(uint64(cfg.Height), 10) + " " +
					string(cfg.Format) + "): " + cfgErr.Message,
			)
		}
		a.surface.config = cfg
		a.surface.hasConfig = true
		a.surface.gen = dev.Generation
		a.surface.askedW = a.width
		a.surface.askedH = a.height
		a.surface.alpha = frame.Alpha
	}

	// Acquire the next swapchain texture and turn each status other than success
	// into its outcome.
	cfg := a.surface.config
	status, target := a.surface.surface.GetCurrentTexture()
	switch status {
	case SurfaceTextureSuccess, SurfaceTextureSuboptimal:
	case SurfaceTextureTimeout:
		return ShownTimeout, nil
	case SurfaceTextureOccluded:
		return ShownHidden, nil
	case SurfaceTextureOutdated:
		a.surface.hasConfig = false
		return ShownOutdated, nil
	case SurfaceTextureLost:
		a.surface.surface.Close()
		a.surface = nil
		return ShownHidden, errSurfaceLost
	case SurfaceTextureValidation:
		if a.isDeviceLost(dev) {
			return ShownHidden, nil
		}
		return ShownHidden, errSurfaceTextureUnavailable
	}

	// Copy directly when size, format, and COPY_DST match; otherwise blit scaled.
	encoder := dev.Device.CreateCommandEncoder()
	srcSize := frame.Texture.Size()
	sameSize := srcSize.Width == cfg.Width && srcSize.Height == cfg.Height
	if sameSize && cfg.Format == frame.Texture.Format() && (cfg.Usage&SurfaceUsageCopyDst) != 0 {
		encoder.CopyTextureToTexture(
			wgpu.TexelCopyTextureInfo{Texture: frame.Texture},
			wgpu.TexelCopyTextureInfo{Texture: target.Texture},
			srcSize,
		)
	} else {
		blit.Draw(dev, encoder, frame.Texture, target.Texture, cfg.Format)
	}

	// Submit the encoded commands and present the texture.
	var unlock func()
	if dev.OnSubmitLock != nil {
		unlock = dev.OnSubmitLock()
	}
	dev.Queue.Submit([]wgpu.CommandBuffer{encoder.Finish()})
	a.surface.surface.Present(target)
	if unlock != nil {
		unlock()
	}
	return ShownYes, nil
}
