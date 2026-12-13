// Package mobile embeds IsoJS in mobile apps.
//
// A Program is compiled once from source with NewProgram and can then be run any number of
// times. Program.Run and Program.RunBytes execute it against JSON input under the limits given
// by RunOptions (time and memory budgets, among others). Failures are reported as
// *IsoJSError, whose Kind classifies the failure for the host.
//
// Program.StartLive starts a LiveRun: a long-running program that exchanges messages with the
// host and can be paused, resumed, and snapshotted while it runs in time slices.
//
// A ValueEncoder, built from an EncodeValues implementation, converts a program's result into
// a host-defined byte encoding instead of JSON.
//
// GPU canvases of a live run are replayed on a shared device and presented into native
// surfaces by the mobile/gpu package; the types, constants, and functions the host needs from
// it are re-exported here, together with the core Failure and HostValue types.
package mobile

import (
	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

// Failure is a typed runtime failure raised by a host component or encoder.
type Failure = core.Failure

// HostValue is a value crossing the boundary between a program and its host.
type HostValue = core.HostValue

// GpuCanvasState is what a GPU canvas shows, as told to the host.
type GpuCanvasState = gpu.GpuCanvasState

// GpuCanvasStateKind enumerates what a GPU canvas can show.
type GpuCanvasStateKind = gpu.GpuCanvasStateKind

// GpuErrorKind says whether a GPU error is the program's or the client's.
type GpuErrorKind = gpu.GpuErrorKind

// GpuFailure is a GPU failure of a GpuSurface, or of GPU work a host draws into one.
type GpuFailure = gpu.GpuFailure

// GpuSurface is a native surface a GPU canvas is presented into.
type GpuSurface = gpu.GpuSurface

// GpuDeviceInfo describes the shared GPU device once made.
type GpuDeviceInfo = gpu.GpuDeviceInfo

// GpuStats accumulates GPU replay and present timings.
type GpuStats = gpu.GpuStats

const (
	// GpuErrorProgram is the program's error (for example invalid WGSL): report it.
	GpuErrorProgram = gpu.GpuErrorProgram
	// GpuErrorClient is the client's error (no GPU, a driver failure): log it.
	GpuErrorClient = gpu.GpuErrorClient
)

const (
	// CanvasLive means the canvas has an image.
	CanvasLive = gpu.CanvasLive
	// CanvasUnavailable means there is no GPU here.
	CanvasUnavailable = gpu.CanvasUnavailable
	// CanvasStopped means an error stopped the canvas for the rest of the run.
	CanvasStopped = gpu.CanvasStopped
	// CanvasLost means the device was lost until the program draws again.
	CanvasLost = gpu.CanvasLost
)

// LiveCanvasState returns a CanvasLive state; opaque says the canvas has no transparency.
func LiveCanvasState(opaque bool) GpuCanvasState { return gpu.LiveCanvasState(opaque) }

// UnavailableCanvasState returns a CanvasUnavailable state saying why there is no GPU.
func UnavailableCanvasState(reason string) GpuCanvasState {
	return gpu.UnavailableCanvasState(reason)
}

// StoppedCanvasState returns a CanvasStopped state for an error at an optional program position.
func StoppedCanvasState(kind GpuErrorKind, message string, report bool, line, column *uint32) GpuCanvasState {
	return gpu.StoppedCanvasState(kind, message, report, line, column)
}

// LostCanvasState returns a CanvasLost state with the device loss's reason.
func LostCanvasState(reason string) GpuCanvasState { return gpu.LostCanvasState(reason) }

// ClientFailure returns a client GPU failure for reason.
func ClientFailure(reason string) *GpuFailure { return gpu.ClientFailure(reason) }

// ProgramFailure returns a program GPU failure (a WGSL error) for reason.
func ProgramFailure(reason string) *GpuFailure { return gpu.ProgramFailure(reason) }

// MetalLayer wraps a CAMetalLayer pointer as a GpuSurface.
func MetalLayer(pointer uint64) (*GpuSurface, error) { return gpu.MetalLayer(pointer) }

// AndroidWindow wraps an ANativeWindow pointer as a GpuSurface.
func AndroidWindow(pointer uint64) (*GpuSurface, error) { return gpu.AndroidWindow(pointer) }

// GpuDevice returns the shared device's info if one is made, or nil.
func GpuDevice() *GpuDeviceInfo { return gpu.GpuDevice() }

// GpuFailDevices has every device made from now on fail, afterMs milliseconds into making it.
func GpuFailDevices(afterMs uint64) { gpu.GpuFailDevices(afterMs) }

// GpuInputFormat overrides the canvas format reported to programs.
func GpuInputFormat(format string) { gpu.GpuInputFormat(format) }

// GpuLoseDevice destroys the shared device, as a driver reset would lose it.
func GpuLoseDevice() { gpu.GpuLoseDevice() }

// GpuLoseDeviceAtFrameEnd has the run that next ends a frame lose the device right then.
func GpuLoseDeviceAtFrameEnd(finished bool) { gpu.GpuLoseDeviceAtFrameEnd(finished) }

// GpuSubmitTimes returns the GPU time in milliseconds of each submit since the last call.
func GpuSubmitTimes() []float64 { return gpu.GpuSubmitTimes() }

// GpuWaitIdle waits until the GPU is done with everything submitted to the shared device.
func GpuWaitIdle() { gpu.GpuWaitIdle() }
