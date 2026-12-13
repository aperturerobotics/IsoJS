package gpu

import (
	"sync"
	"testing"
)

type spyLoss struct {
	mu       sync.Mutex
	lost     int
	replaced int
	reason   string
	msg      string
	ch       chan struct{}
}

func (s *spyLoss) Lost(reason, message string) {
	s.mu.Lock()
	s.lost++
	s.reason = reason
	s.msg = message
	s.mu.Unlock()
}

func (s *spyLoss) Replaced() {
	s.mu.Lock()
	s.replaced++
	s.mu.Unlock()
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

func (s *spyLoss) Tick() {}

func TestUnderLimitsAndDescribe(t *testing.T) {
	// Verify Under formats each deficient limit in WebGPU camelCase.
	spec := DeviceLimits()
	if got := Under(spec, spec); got != "" {
		t.Fatalf("expected empty diff for matching spec, got %q", got)
	}
	has := spec
	has.MaxStorageBuffersPerShaderStage = 4
	has.MaxTextureDimension2D = 2048
	has.MinUniformBufferOffsetAlignment = 512
	has.MaxComputeWorkgroupStorageSize = 32768
	want := "maxTextureDimension2D 2048 (needs 4096), maxStorageBuffersPerShaderStage 4 (needs 8), minUniformBufferOffsetAlignment 512 (needs 256 or less)"
	if got := Under(spec, has); got != want {
		t.Fatalf("Under mismatch: got=%q want=%q", got, want)
	}

	desc := Describe(AdapterInfo{Name: "Apple M3", Backend: BackendMetal, Driver: "  ", DriverInfo: "15.0"})
	if desc != "Apple M3, Metal, driver 15.0" {
		t.Fatalf("unexpected Describe output: %q", desc)
	}
}

func TestManagerLifecycleAndLoss(t *testing.T) {
	// Test async device creation, submission watching, and device-loss replacement.
	mgr := NewManager(nil)
	spy := &spyLoss{ch: make(chan struct{}, 4)}
	mgr.Subscribe(spy)

	if dev, err, ok := mgr.Ready(); ok || dev != nil || err != nil {
		t.Fatalf("expected idle manager to report not ready")
	}

	dev1, err := mgr.Get()
	if err != nil || dev1 == nil || dev1.Generation != 1 {
		t.Fatalf("expected generation 1 device, got %+v, %v", dev1, err)
	}
	if mgr.Current() != dev1 {
		t.Fatalf("Current() should return active device")
	}
	<-spy.ch

	unlock := mgr.Submits()
	w := WatchSubmits(dev1)
	unlock()
	if w.Done(dev1) {
		t.Fatalf("watch should not be done before completion or loss")
	}

	// Simulate device loss and verify generation increments.
	mgr.NotifyLost(dev1.Generation, "unknown", "reset")
	if !w.Done(dev1) {
		t.Fatalf("watch should report done once its device is lost")
	}
	<-spy.ch

	dev2, err := mgr.Get()
	if err != nil || dev2 == nil || dev2.Generation != 2 {
		t.Fatalf("expected generation 2 device after loss, got %+v, %v", dev2, err)
	}
	spy.mu.Lock()
	if spy.lost != 1 || spy.reason != "unknown" || spy.msg != "reset" {
		t.Fatalf("unexpected loss notification: %+v", spy)
	}
	spy.mu.Unlock()
}

func TestPackageLevelPrepareAndSubmits(t *testing.T) {
	// Exercise package-level default-manager Prepare, Get, Ready, and Submits wrappers.
	Prepare()
	dev, err := Get()
	if err != nil || dev == nil {
		t.Fatalf("Get() = (%v, %v)", dev, err)
	}
	if _, _, ok := Ready(); !ok {
		t.Fatal("expected Ready() after Get()")
	}
	unlock := Submits()
	unlock()
}
