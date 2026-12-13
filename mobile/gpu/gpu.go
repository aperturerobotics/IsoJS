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
	Adapter string
	Backend string
	MadeMs  float64
}

// GpuStats is a run's GPU work so far: batches replayed and canvases presented, with their
// time in microseconds.
type GpuStats struct {
	Batches      uint64
	ReplayUs     float64
	ReplayMaxUs  float64
	Presents     uint64
	PresentUs    float64
	PresentMaxUs float64
}

// Replayed records one replayed GPU batch taking us microseconds.
func (s *GpuStats) Replayed(us float64) {
	s.Batches++
	s.ReplayUs += us
	s.ReplayMaxUs = max(s.ReplayMaxUs, us)
}

// Presented records one presented canvas frame taking us microseconds.
func (s *GpuStats) Presented(us float64) {
	s.Presents++
	s.PresentUs += us
	s.PresentMaxUs = max(s.PresentMaxUs, us)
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

// GpuCanvasState is what a GPU canvas shows, as told to the host.
//
// Opaque applies to CanvasLive; Reason to CanvasUnavailable and CanvasLost; Kind, Message,
// Report, Line, and Column to CanvasStopped. With Report, a program error is reported once;
// a client error is logged.
type GpuCanvasState struct {
	State   GpuCanvasStateKind
	Opaque  bool
	Reason  string
	Kind    GpuErrorKind
	Message string
	Report  bool
	Line    *uint32
	Column  *uint32
}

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

// GpuFailure is a GPU failure of a GpuSurface, or of GPU work a host draws into one.
type GpuFailure struct {
	Kind   GpuErrorKind
	Reason string
}

// Error returns the failure's reason.
func (f *GpuFailure) Error() string {
	return f.Reason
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

// Test hook state, shared by every run in the process.
var (
	submitMu    sync.Mutex
	recording   bool
	submitTimes []float64

	loseAtFrameEnd atomic.Uint32

	failMu    sync.Mutex
	failAfter *time.Duration

	formatMu    sync.Mutex
	inputFormat *string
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
		time.Sleep(time.Millisecond)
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
	// Start recording and drain the times collected since the last call.
	submitMu.Lock()
	defer submitMu.Unlock()
	recording = true
	out := submitTimes
	submitTimes = nil
	if out == nil {
		return []float64{}
	}
	return out
}

// recordSubmitTime adds one submit's GPU time in milliseconds, if recording has started.
func recordSubmitTime(ms float64) {
	submitMu.Lock()
	if recording {
		submitTimes = append(submitTimes, ms)
	}
	submitMu.Unlock()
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
	failMu.Lock()
	failAfter = &d
	failMu.Unlock()
}

// errDeviceFailed is the failure of a device made while GpuFailDevices is in effect.
var errDeviceFailed = errors.New("the GPU device could not be made")

// failDevice reports whether devices must fail, after waiting the configured delay.
func failDevice() error {
	// Read the configured delay, if any, and fail once it has passed.
	failMu.Lock()
	d := failAfter
	failMu.Unlock()
	if d == nil {
		return nil
	}
	time.Sleep(*d)
	return errDeviceFailed
}

// GpuInputFormat has LiveGpu.Input's format say format: a program may configure either
// canvas format.
func GpuInputFormat(format string) {
	formatMu.Lock()
	inputFormat = &format
	formatMu.Unlock()
}

// inputFormatOverride returns the format set by GpuInputFormat, if any.
func inputFormatOverride() (string, bool) {
	formatMu.Lock()
	defer formatMu.Unlock()
	if inputFormat == nil {
		return "", false
	}
	return *inputFormat, true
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
