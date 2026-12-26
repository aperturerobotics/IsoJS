package gpu

import (
	"errors"
	"testing"
	"time"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

// reset stops recording and drops the collected times.
func (l *submitLog) reset() {
	l.mu.Lock()
	l.recording.Store(false)
	l.times = nil
	l.mu.Unlock()
}

// resetHooks clears every test hook and gives the process a fresh, unmade shared device.
func resetHooks(t *testing.T) {
	t.Helper()
	submits.reset()
	loseAtFrameEnd.Store(0)
	failAfter.Store(nil)
	inputFormat.Store(nil)
	defaultManager = NewManager(nil)
}

// needsDevice skips a test on platforms without a GPU backend.
func needsDevice(t *testing.T) {
	t.Helper()
	if _, err := Format(); err != nil {
		t.Skipf("no GPU backend: %v", err)
	}
}

func TestGpuStatsReplayedAndPresented(t *testing.T) {
	var stats GpuStats
	stats.Replayed(12.5)
	stats.Replayed(30.0)
	stats.Replayed(10.0)
	if stats.Batches != 3 || stats.ReplayUs != 52.5 || stats.ReplayMaxUs != 30.0 {
		t.Fatalf("unexpected replay stats: %+v", stats)
	}
	stats.Presented(5.0)
	stats.Presented(8.5)
	if stats.Presents != 2 || stats.PresentUs != 13.5 || stats.PresentMaxUs != 8.5 {
		t.Fatalf("unexpected present stats: %+v", stats)
	}
}

func TestCanvasStates(t *testing.T) {
	if live := LiveCanvasState(true); live.State != CanvasLive || !live.Opaque {
		t.Fatalf("unexpected LiveCanvasState: %+v", live)
	}
	if unavail := UnavailableCanvasState("no vulkan"); unavail.State != CanvasUnavailable || unavail.Reason != "no vulkan" {
		t.Fatalf("unexpected UnavailableCanvasState: %+v", unavail)
	}
	line := uint32(14)
	stopped := StoppedCanvasState(GpuErrorProgram, "bad wgsl", true, &line, nil)
	if stopped.State != CanvasStopped || stopped.Kind != GpuErrorProgram || stopped.Message != "bad wgsl" ||
		!stopped.Report || *stopped.Line != 14 || stopped.Column != nil {
		t.Fatalf("unexpected StoppedCanvasState: %+v", stopped)
	}
	if lost := LostCanvasState("driver reset"); lost.State != CanvasLost || lost.Reason != "driver reset" {
		t.Fatalf("unexpected LostCanvasState: %+v", lost)
	}
}

func TestGpuFailure(t *testing.T) {
	if f := ClientFailure("oom"); f.Kind != GpuErrorClient || f.Error() != "oom" {
		t.Fatalf("unexpected ClientFailure: %+v", f)
	}
	if f := ProgramFailure("wgsl"); f.Kind != GpuErrorProgram || f.Error() != "wgsl" {
		t.Fatalf("unexpected ProgramFailure: %+v", f)
	}

	// A replay engine error keeps its kind and message.
	program := FromGpuError(&basegpu.GpuError{Kind: basegpu.ErrorProgram, Message: "bad shader"})
	if program.Kind != GpuErrorProgram || program.Reason != "bad shader" {
		t.Fatalf("unexpected program FromGpuError: %+v", program)
	}
	client := FromGpuError(&basegpu.GpuError{Kind: basegpu.ErrorClient, Message: "hung"})
	if client.Kind != GpuErrorClient || client.Reason != "hung" {
		t.Fatalf("unexpected client FromGpuError: %+v", client)
	}

	// A surface constructor's failure is a client GpuFailure.
	_, err := metalLayerForOS(0, "darwin", nil)
	var failure *GpuFailure
	if !errors.As(err, &failure) || failure.Kind != GpuErrorClient {
		t.Fatalf("expected client GpuFailure, got %v", err)
	}
}

func TestGpuSubmitTimes(t *testing.T) {
	resetHooks(t)
	t.Cleanup(func() { resetHooks(t) })

	// Times before the first call are not recorded; the first call returns an empty slice.
	recordSubmitTime(9)
	if times := GpuSubmitTimes(); times == nil || len(times) != 0 {
		t.Fatalf("expected empty initial submit times, got %v", times)
	}
	recordSubmitTime(1.5)
	recordSubmitTime(2.25)
	if times := GpuSubmitTimes(); len(times) != 2 || times[0] != 1.5 || times[1] != 2.25 {
		t.Fatalf("unexpected submit times: %v", times)
	}

	// A completed submission watch records its time once.
	w := WatchSubmits(&Dev{})
	w.Complete()
	w.Complete()
	if times := GpuSubmitTimes(); len(times) != 1 || times[0] < 0 {
		t.Fatalf("expected one watched submit time, got %v", times)
	}
}

func TestGpuLoseDeviceAtFrameEnd(t *testing.T) {
	resetHooks(t)
	t.Cleanup(func() { resetHooks(t) })
	GpuLoseDeviceAtFrameEnd(false)
	if flag := takeLoseAtFrameEnd(); flag != 1 {
		t.Fatalf("expected flag 1, got %d", flag)
	}
	GpuLoseDeviceAtFrameEnd(true)
	if flag := takeLoseAtFrameEnd(); flag != 2 {
		t.Fatalf("expected flag 2, got %d", flag)
	}
	if flag := takeLoseAtFrameEnd(); flag != 0 {
		t.Fatalf("expected the flag to be cleared, got %d", flag)
	}

	// The run that next ends a frame destroys its device.
	eng := newFakeEngine("rgba8unorm")
	dev := &Dev{Generation: 1, Format: "rgba8unorm", Engine: func(string) (GpuEngine, error) { return eng, nil }}
	live := New(&fakeContext{}, &fakeDeviceMgr{format: "rgba8unorm", ready: true, dev: dev})
	_ = live.Input()
	GpuLoseDeviceAtFrameEnd(false)
	live.EndFrame()
	if !dev.destroyed.Load() || eng.endFrames != 1 {
		t.Fatalf("expected the frame to end and the device to be destroyed (endFrames=%d)", eng.endFrames)
	}
}

func TestGpuInputFormat(t *testing.T) {
	resetHooks(t)
	t.Cleanup(func() { resetHooks(t) })
	if _, ok := inputFormatOverride(); ok {
		t.Fatal("expected no input format before GpuInputFormat")
	}
	GpuInputFormat("bgra8unorm")
	if format, ok := inputFormatOverride(); !ok || format != "bgra8unorm" {
		t.Fatalf("unexpected input format: %q, %v", format, ok)
	}

	// A run's input reports the overridden format.
	live := New(&fakeContext{}, &fakeDeviceMgr{format: "rgba8unorm"})
	in := live.Input()
	if format, _ := in.Get("format"); format.Str != "bgra8unorm" {
		t.Fatalf("expected overridden format, got %+v", in)
	}
}

func TestGpuDeviceWaitIdleAndLoseDevice(t *testing.T) {
	needsDevice(t)
	resetHooks(t)
	t.Cleanup(func() { resetHooks(t) })

	// Before the device is made there is no info, and waiting is a no-op.
	if info := GpuDevice(); info != nil {
		t.Fatalf("expected nil device before creation, got %+v", info)
	}
	GpuWaitIdle()
	spy := &spyLoss{ch: make(chan struct{}, 4)}
	defaultManager.Subscribe(spy)
	dev, err := Get()
	if err != nil || dev == nil {
		t.Fatalf("expected default device, got %v, %v", dev, err)
	}
	<-spy.ch
	info := GpuDevice()
	if info == nil || info.Adapter != "default" || info.Backend != string(dev.Backend) || info.MadeMs < 0 {
		t.Fatalf("unexpected GpuDeviceInfo: %+v", info)
	}
	GpuWaitIdle()

	// Losing the device tells every listener and makes a replacement.
	GpuLoseDevice()
	if !dev.IsLost() {
		t.Fatal("expected device to be lost after GpuLoseDevice")
	}
	select {
	case <-spy.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the replacement device")
	}
	spy.mu.Lock()
	lost, reason := spy.lost, spy.reason
	spy.mu.Unlock()
	if lost != 1 || reason != "destroyed" {
		t.Fatalf("unexpected loss notification: lost=%d reason=%q", lost, reason)
	}
	if next, err := Get(); err != nil || next.Generation != dev.Generation+1 {
		t.Fatalf("expected a replacement device, got %+v, %v", next, err)
	}
}

func TestGpuFailDevices(t *testing.T) {
	needsDevice(t)
	resetHooks(t)
	t.Cleanup(func() { resetHooks(t) })
	GpuFailDevices(1)
	if _, err := Get(); err == nil || err.Error() != errDeviceFailed.Error() {
		t.Fatalf("expected device creation to fail, got %v", err)
	}
	if info := GpuDevice(); info != nil {
		t.Fatalf("expected no device info after a failed creation, got %+v", info)
	}

	// The failure is told to runs as an unavailable GPU.
	if _, errMsg, ready := Ready(); !ready || errMsg == nil {
		t.Fatalf("expected the device to be unavailable, got ready=%v err=%v", ready, errMsg)
	}
}
