// Package gpu runs a live run's GPU canvases on mobile: the run's GPU batches are replayed on the
// app's one shared device, and each canvas is presented into a native surface the app attaches.
// The app only places the surfaces and shows placeholders, driven by GpuCanvasState.
package gpu

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// GpuDeviceInfo describes the shared GPU device once made: its adapter's name, its backend,
// and how long making it took.
type GpuDeviceInfo struct {
	// Adapter is the adapter's name.
	Adapter string
	// Backend is the graphics API's name.
	Backend string
	// MadeMs is how long making the device took, in milliseconds.
	MadeMs float64
}

// GpuErrorKind says whose a GPU error is.
type GpuErrorKind uint8

const (
	// GpuErrorProgram is the program's error (for example invalid WGSL): report it.
	GpuErrorProgram GpuErrorKind = iota
	// GpuErrorClient is the client's error (no GPU, a driver failure, out of GPU memory): log it.
	GpuErrorClient
)

// GpuCanvasStateKind enumerates what a GPU canvas can show.
type GpuCanvasStateKind uint8

const (
	// CanvasLive means the canvas has an image: show its surface without the placeholder.
	CanvasLive GpuCanvasStateKind = iota
	// CanvasUnavailable means there is no GPU here: every GPU canvas of the run shows its placeholder.
	CanvasUnavailable
	// CanvasStopped means an error stopped the canvas for the rest of the run.
	CanvasStopped
	// CanvasLost means the device was lost: the placeholder until the program draws again.
	CanvasLost
)

// LiveCanvasState returns a CanvasLive state; opaque says the canvas has no transparency.
func LiveCanvasState(opaque bool) GpuCanvasState {
	return GpuCanvasState{State: CanvasLive, Opaque: opaque}
}

// UnavailableCanvasState returns a CanvasUnavailable state saying why there is no GPU.
func UnavailableCanvasState(reason string) GpuCanvasState {
	return GpuCanvasState{State: CanvasUnavailable, Reason: reason}
}

// StoppedCanvasState returns a CanvasStopped state for an error at an optional program position.
func StoppedCanvasState(kind GpuErrorKind, message string, report bool, line, column *uint32) GpuCanvasState {
	return GpuCanvasState{
		State:   CanvasStopped,
		Kind:    kind,
		Message: message,
		Report:  report,
		Line:    line,
		Column:  column,
	}
}

// LostCanvasState returns a CanvasLost state with the device loss's reason.
func LostCanvasState(reason string) GpuCanvasState {
	return GpuCanvasState{State: CanvasLost, Reason: reason}
}

// ClientFailure returns a client failure (no GPU, not a surface) for reason.
func ClientFailure(reason string) *GpuFailure {
	return &GpuFailure{Kind: GpuErrorClient, Reason: reason}
}

// ProgramFailure returns a program failure (a WGSL error) for reason.
func ProgramFailure(reason string) *GpuFailure {
	return &GpuFailure{Kind: GpuErrorProgram, Reason: reason}
}

// FromGpuError converts a replay engine error into a GpuFailure of the same kind.
func FromGpuError(e *basegpu.GpuError) *GpuFailure {
	if e.Kind == basegpu.ErrorProgram {
		return ProgramFailure(e.Message)
	}
	return ClientFailure(e.Message)
}

// submitLog collects each submit's GPU time once recording has started. Its mutex guards both
// fields.
type submitLog struct {
	mu        sync.Mutex
	recording atomic.Bool
	times     []float64
}

// Test hook state, shared by every run in the process.
var (
	submits submitLog

	loseAtFrameEnd atomic.Uint32

	failAfter   atomic.Pointer[time.Duration]
	inputFormat atomic.Pointer[string]
)

// GpuLoseDevice destroys the shared device, as a driver reset would lose it: every run is told,
// and a new device is made. A device still being made is waited for, then lost.
func GpuLoseDevice() {
	// Destroy the device, then poll until the loss has been seen.
	dev, err := Get()
	if err != nil || dev == nil {
		return
	}
	dev.Destroy()
	dev.Poll(true)
	for range 100 {
		if !dev.Poll(false) {
			break
		}
		time.Sleep(time.Millisecond) //gostyle:timer external
	}
}

// GpuWaitIdle waits until the GPU is done with everything submitted to the shared device,
// once it is made.
func GpuWaitIdle() {
	if dev := Current(); dev != nil {
		dev.Poll(true)
	}
}

// GpuSubmitTimes returns the GPU time in milliseconds of each submit since the last call;
// the first call starts recording.
func GpuSubmitTimes() []float64 {
	return submits.drain()
}

// drain starts recording and returns the times collected since the last drain.
func (l *submitLog) drain() []float64 {
	// Start recording and take the times collected so far.
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recording.Store(true)
	out := l.times
	l.times = nil
	if out == nil {
		return []float64{}
	}
	return out
}

// add records one submit's GPU time in milliseconds, if recording has started.
func (l *submitLog) add(ms float64) {
	if !l.recording.Load() {
		return
	}
	l.mu.Lock()
	if l.recording.Load() {
		l.times = append(l.times, ms)
	}
	l.mu.Unlock()
}

// recordSubmitTime adds one submit's GPU time in milliseconds, if recording has started.
func recordSubmitTime(ms float64) {
	submits.add(ms)
}

// GpuLoseDeviceAtFrameEnd has the run that next ends a frame lose the device right then, with
// that frame's last batch in flight; finished says some of its work was seen finished before.
func GpuLoseDeviceAtFrameEnd(finished bool) {
	flag := uint32(1)
	if finished {
		flag = 2
	}
	loseAtFrameEnd.Store(flag)
}

// takeLoseAtFrameEnd returns and clears the pending frame-end loss: 0 none, 1 without work
// seen finished, 2 with.
func takeLoseAtFrameEnd() uint32 {
	return loseAtFrameEnd.Swap(0)
}

// GpuFailDevices has every device made from now on fail, afterMs milliseconds into making it.
func GpuFailDevices(afterMs uint64) {
	// Store the delay every later device creation waits before failing.
	d := time.Duration(afterMs) * time.Millisecond
	failAfter.Store(&d)
}

// errDeviceFailed is the failure of a device made while GpuFailDevices is in effect.
var errDeviceFailed = errors.New("the GPU device could not be made")

// failDevice reports whether devices must fail, after waiting the configured delay.
func failDevice() error {
	// Read the configured delay, if any, and fail once it has passed.
	d := failAfter.Load()
	if d == nil {
		return nil
	}
	time.Sleep(*d) //gostyle:timer deadline
	return errDeviceFailed
}

// GpuInputFormat has LiveGpu.Input's format say format: a program may configure either
// canvas format.
func GpuInputFormat(format string) {
	inputFormat.Store(&format)
}

// inputFormatOverride returns the format set by GpuInputFormat, if any.
func inputFormatOverride() (string, bool) {
	f := inputFormat.Load()
	if f == nil {
		return "", false
	}
	return *f, true
}

// GpuDevice returns the shared device's info if one is made, or nil before that or without one.
func GpuDevice() *GpuDeviceInfo {
	dev := Current()
	if dev == nil {
		return nil
	}
	return &GpuDeviceInfo{
		Adapter: dev.Adapter,
		Backend: string(dev.Backend),
		MadeMs:  dev.MadeMs,
	}
}
