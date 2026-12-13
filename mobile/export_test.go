package mobile

import (
	"errors"
	"runtime"
	"testing"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

func TestCoreAliases(t *testing.T) {
	// Verify Failure and HostValue alias isojs/core directly.
	var f Failure = core.Failure{Kind: "TypeError", Message: "bad"}
	var cf core.Failure = f
	if cf.Error() != "TypeError: bad" {
		t.Fatalf("Failure.Error() = %q", cf.Error())
	}
	var v HostValue = core.HostValue{Str: "x"}
	var cv core.HostValue = v
	if cv.Str != "x" {
		t.Fatalf("HostValue.Str = %q", cv.Str)
	}
}

func TestGpuTypeAliases(t *testing.T) {
	// Verify re-exported GPU types alias isojs/mobile/gpu directly.
	var s GpuCanvasState = gpu.GpuCanvasState{State: gpu.CanvasLost}
	var k GpuCanvasStateKind = s.State
	var ek GpuErrorKind = gpu.GpuErrorClient
	var fail *GpuFailure = &gpu.GpuFailure{Kind: ek, Reason: "r"}
	var surf *GpuSurface = (*gpu.GpuSurface)(nil)
	var info *GpuDeviceInfo = &gpu.GpuDeviceInfo{Adapter: "a"}

	var stats GpuStats = gpu.GpuStats{}
	stats.Replayed(3)
	stats.Presented(4)
	if k != CanvasLost || fail.Error() != "r" || surf != nil || info.Adapter != "a" {
		t.Fatal("aliases do not match the mobile/gpu types")
	}
	if stats.Batches != 1 || stats.ReplayMaxUs != 3 || stats.Presents != 1 || stats.PresentMaxUs != 4 {
		t.Fatalf("GpuStats = %+v", stats)
	}
}

func TestGpuConstants(t *testing.T) {
	// Verify re-exported GPU error and canvas state constants match mobile/gpu.
	if GpuErrorProgram != gpu.GpuErrorProgram || GpuErrorClient != gpu.GpuErrorClient {
		t.Fatal("GPU error kinds differ from mobile/gpu")
	}
	if GpuErrorProgram == GpuErrorClient {
		t.Fatal("GPU error kinds must be distinct")
	}
	kinds := []GpuCanvasStateKind{CanvasLive, CanvasUnavailable, CanvasStopped, CanvasLost}
	want := []gpu.GpuCanvasStateKind{gpu.CanvasLive, gpu.CanvasUnavailable, gpu.CanvasStopped, gpu.CanvasLost}
	seen := map[GpuCanvasStateKind]bool{}
	for i, k := range kinds {
		if k != want[i] {
			t.Fatalf("canvas state %d = %v, want %v", i, k, want[i])
		}
		if seen[k] {
			t.Fatalf("canvas state %v repeated", k)
		}
		seen[k] = true
	}
}

func TestCanvasStateConstructors(t *testing.T) {
	// Verify each canvas state constructor sets its state and fields.
	if s := LiveCanvasState(true); s.State != CanvasLive || !s.Opaque {
		t.Fatalf("LiveCanvasState = %+v", s)
	}
	if s := UnavailableCanvasState("no gpu"); s.State != CanvasUnavailable || s.Reason != "no gpu" {
		t.Fatalf("UnavailableCanvasState = %+v", s)
	}
	line, col := uint32(3), uint32(7)
	s := StoppedCanvasState(GpuErrorProgram, "bad wgsl", true, &line, &col)
	if s.State != CanvasStopped || s.Kind != GpuErrorProgram || s.Message != "bad wgsl" || !s.Report ||
		s.Line == nil || *s.Line != 3 || s.Column == nil || *s.Column != 7 {
		t.Fatalf("StoppedCanvasState = %+v", s)
	}
	if s := LostCanvasState("reset"); s.State != CanvasLost || s.Reason != "reset" {
		t.Fatalf("LostCanvasState = %+v", s)
	}

	// Verify transparent live state and client stopped state without location.
	if s := LiveCanvasState(false); s.State != CanvasLive || s.Opaque {
		t.Fatalf("LiveCanvasState(false) = %+v", s)
	}
	s = StoppedCanvasState(GpuErrorClient, "driver", false, nil, nil)
	if s.State != CanvasStopped || s.Kind != GpuErrorClient || s.Message != "driver" || s.Report ||
		s.Line != nil || s.Column != nil {
		t.Fatalf("StoppedCanvasState(client) = %+v", s)
	}
}

func TestFailureConstructors(t *testing.T) {
	c := ClientFailure("no gpu")
	if c.Kind != GpuErrorClient || c.Error() != "no gpu" {
		t.Fatalf("ClientFailure = %+v", c)
	}
	p := ProgramFailure("bad wgsl")
	if p.Kind != GpuErrorProgram || p.Error() != "bad wgsl" {
		t.Fatalf("ProgramFailure = %+v", p)
	}
}

func TestSurfaceConstructors(t *testing.T) {
	// Verify null pointers are rejected on every platform.
	makers := map[string]func(uint64) (*GpuSurface, error){
		"MetalLayer":    MetalLayer,
		"AndroidWindow": AndroidWindow,
	}
	for name, make := range makers {
		surf, err := make(0)
		requireClientFailure(t, name+"(0)", surf, err)
	}

	const ptr = uint64(0x1234)
	switch runtime.GOOS {
	case "darwin", "ios":
		surf, err := MetalLayer(ptr)
		if err != nil || surf == nil {
			t.Fatalf("MetalLayer(%#x) = %v, %v; want a surface", ptr, surf, err)
		}
		if got, ok := surf.Layer(); !ok || got != uintptr(ptr) {
			t.Fatalf("MetalLayer(%#x).Layer() = %#x, %v", ptr, got, ok)
		}
		surf.Close()
		surf, err = AndroidWindow(ptr)
		requireClientFailure(t, "AndroidWindow(0x1234)", surf, err)
	case "android":
		surf, err := AndroidWindow(ptr)
		if err != nil || surf == nil {
			t.Fatalf("AndroidWindow(%#x) = %v, %v; want a surface", ptr, surf, err)
		}
		if got, ok := surf.Window(); !ok || got != uintptr(ptr) {
			t.Fatalf("AndroidWindow(%#x).Window() = %#x, %v", ptr, got, ok)
		}
		surf.Close()
		surf, err = MetalLayer(ptr)
		requireClientFailure(t, "MetalLayer(0x1234)", surf, err)
	default:
		for name, make := range makers {
			surf, err := make(ptr)
			requireClientFailure(t, name+"(0x1234)", surf, err)
		}
	}
}

func requireClientFailure(t *testing.T, call string, surf *GpuSurface, err error) {
	// Assert the surface constructor returned a client GpuFailure.
	t.Helper()
	if surf != nil || err == nil {
		t.Fatalf("%s = %v, %v; want an error", call, surf, err)
	}
	var gf *GpuFailure
	if !errors.As(err, &gf) || gf.Kind != GpuErrorClient {
		t.Fatalf("%s error = %v; want a client GpuFailure", call, err)
	}
}

func TestGpuTestHooks(t *testing.T) {
	// Signatures of every hook; behavior is checked by the focused tests at the end of this file.
	var (
		_ func(uint64)          = GpuFailDevices
		_ func(string)          = GpuInputFormat
		_ func()                = GpuLoseDevice
		_ func(bool)            = GpuLoseDeviceAtFrameEnd
		_ func() []float64      = GpuSubmitTimes
		_ func()                = GpuWaitIdle
		_ func() *GpuDeviceInfo = GpuDevice
	)
	if times := GpuSubmitTimes(); times == nil {
		t.Fatal("GpuSubmitTimes returned nil")
	}
	GpuWaitIdle()
	if info := GpuDevice(); info != nil && info.Adapter == "" && info.Backend == "" {
		t.Fatalf("GpuDevice = %+v", info)
	}
}

func TestContractSymbols(t *testing.T) {
	var err error = &IsoJSError{}
	_ = err
	var _ RunOptions
	var _ *Program
	var _ *LiveRun
	var _ *ValueEncoder
}

// fakeLiveContext is a gpu.LiveContext that ignores everything.
type fakeLiveContext struct{}

func (fakeLiveContext) Deliver(core.HostValue)                  {}
func (fakeLiveContext) Wake()                                   {}
func (fakeLiveContext) Interrupted() bool                       { return false }
func (fakeLiveContext) PostLocation() *core.Location            { return nil }
func (fakeLiveContext) OnGpuCanvas(*string, gpu.GpuCanvasState) {}

// fakeDevices is a gpu.DeviceManager over mgr; without mgr no device is ever ready.
type fakeDevices struct{ mgr *gpu.Manager }

func (d fakeDevices) Prepare() {
	if d.mgr != nil {
		d.mgr.Prepare()
	}
}
func (fakeDevices) Subscribe(gpu.LossListener) {}
func (d fakeDevices) Ready() (*gpu.Dev, string, bool) {
	if d.mgr == nil {
		return nil, "", false
	}
	dev, err, ready := d.mgr.Ready()
	if err != nil {
		return nil, err.Error(), ready
	}
	return dev, "", ready
}
func (d fakeDevices) Get() (*gpu.Dev, error) {
	if d.mgr == nil {
		return nil, errors.New("no device")
	}
	return d.mgr.Get()
}
func (d fakeDevices) Current() *gpu.Dev {
	if d.mgr == nil {
		return nil
	}
	return d.mgr.Current()
}
func (fakeDevices) Format() (string, error)                  { return "rgba8unorm", nil }
func (fakeDevices) WatchSubmit(dev *gpu.Dev) *gpu.Watch      { return gpu.WatchSubmits(dev) }
func (fakeDevices) Poll(dev *gpu.Dev, wait bool)             { dev.Poll(wait) }
func (fakeDevices) Settle(*gpu.Dev, *gpu.Watch, func() bool) {}

// fakeEngine is a gpu.GpuEngine that replays nothing.
type fakeEngine struct{}

func (fakeEngine) PreferredFormat() string                    { return "rgba8unorm" }
func (fakeEngine) LastHandle() uint64                         { return 0 }
func (fakeEngine) SavedStops() gpu.SavedStops                 { return gpu.SavedStops{} }
func (fakeEngine) Restored(uint64)                            {}
func (fakeEngine) RestoreStops(gpu.SavedStops)                {}
func (fakeEngine) Reset(*gpu.Dev) *gpu.GpuError               { return nil }
func (fakeEngine) Apply([]gpu.Arg, []byte) *gpu.GpuError      { return nil }
func (fakeEngine) ShapeError([]gpu.Arg, string) *gpu.GpuError { return nil }
func (fakeEngine) EndFrame()                                  {}
func (fakeEngine) Remove(string)                              {}
func (fakeEngine) Resize(string, uint32, uint32)              {}
func (fakeEngine) Error(string) *gpu.GpuError                 { return nil }
func (fakeEngine) Canvas(string) *gpu.CanvasTexture           { return nil }
func (fakeEngine) Lost()                                      {}
func (fakeEngine) Poll() *gpu.GpuError                        { return nil }

func inputFormat(t *testing.T, g *gpu.LiveGpu) string {
	t.Helper()
	field, ok := g.Input().Field("format")
	if !ok {
		t.Fatal("Input() has no format field")
	}
	format, ok := field.AsStr()
	if !ok {
		t.Fatalf("Input() format = %+v; want a string", field)
	}
	return format
}

func TestGpuSubmitTimesRecords(t *testing.T) {
	if times := GpuSubmitTimes(); times == nil || len(times) != 0 {
		t.Fatalf("GpuSubmitTimes() = %v; want an empty slice", times)
	}
	gpu.WatchSubmits(&gpu.Dev{}).Complete()
	times := GpuSubmitTimes()
	if len(times) != 1 || times[0] < 0 {
		t.Fatalf("GpuSubmitTimes() = %v; want one non-negative time", times)
	}
}

func TestGpuInputFormatOverrides(t *testing.T) {
	g := gpu.New(fakeLiveContext{}, fakeDevices{})
	GpuInputFormat("bgra8unorm")
	if got := inputFormat(t, g); got != "bgra8unorm" {
		t.Fatalf("Input() format = %q; want bgra8unorm", got)
	}
	GpuInputFormat("rgba8unorm")
	if got := inputFormat(t, g); got != "rgba8unorm" {
		t.Fatalf("Input() format = %q; want rgba8unorm", got)
	}
}

// devicesFailed records that TestGpuFailDevicesFails ran: GpuFailDevices cannot be undone, so with
// -count > 1 the tests that make devices are skipped on later iterations.
var devicesFailed bool

func skipIfDevicesFailed(t *testing.T) {
	t.Helper()
	if devicesFailed {
		t.Skip("GpuFailDevices already made every later device fail in this process")
	}
}

func TestGpuLoseDeviceAtFrameEndLoses(t *testing.T) {
	skipIfDevicesFailed(t)
	for _, finished := range []bool{false, true} {
		mgr := gpu.NewManager(func(generation uint64) (*gpu.Dev, error) {
			return &gpu.Dev{
				Adapter:    "fake",
				Format:     "rgba8unorm",
				Generation: generation,
				Engine:     func(string) (gpu.GpuEngine, error) { return fakeEngine{}, nil },
			}, nil
		})
		dev, err := mgr.Get()
		if err != nil || dev == nil {
			t.Fatalf("Manager.Get() = %v, %v", dev, err)
		}
		g := gpu.New(fakeLiveContext{}, fakeDevices{mgr: mgr})
		if avail, _ := g.Input().Field("available"); !avail.Bool {
			t.Fatalf("finished=%v: Input() not available", finished)
		}
		GpuLoseDeviceAtFrameEnd(finished)
		g.EndFrame()
		dev.Poll(true)
		if !dev.IsLost() {
			t.Fatalf("finished=%v: device not lost at frame end", finished)
		}
	}
}

func TestGpuSharedDeviceHooks(t *testing.T) {
	// Acquire the shared device and verify GpuDevice and GpuWaitIdle.
	skipIfDevicesFailed(t)
	if _, err := gpu.Format(); err != nil {
		t.Skipf("no GPU backend: %v", err)
	}
	dev, err := gpu.Get()
	if err != nil || dev == nil {
		t.Fatalf("gpu.Get() = %v, %v", dev, err)
	}
	info := GpuDevice()
	if info == nil || info.Adapter != dev.Adapter || info.Backend != string(dev.Backend) || info.MadeMs < 0 {
		t.Fatalf("GpuDevice() = %+v; device %+v", info, dev)
	}

	// Idle wait preserves the device; losing it triggers a replacement generation.
	GpuWaitIdle()
	if dev.IsLost() {
		t.Fatal("GpuWaitIdle lost the device")
	}
	GpuLoseDevice()
	if !dev.IsLost() {
		t.Fatal("GpuLoseDevice did not lose the device")
	}
	next, err := gpu.Get()
	if err != nil || next == nil || next.Generation <= dev.Generation {
		t.Fatalf("gpu.Get() after loss = %+v, %v; want a newer generation than %d", next, err, dev.Generation)
	}
}

// TestGpuFailDevicesFails must stay last: GpuFailDevices affects every later device process-wide.
func TestGpuFailDevicesFails(t *testing.T) {
	devicesFailed = true
	GpuFailDevices(0)
	mgr := gpu.NewManager(func(generation uint64) (*gpu.Dev, error) {
		return &gpu.Dev{Adapter: "fake", Generation: generation}, nil
	})
	if dev, err := mgr.Get(); err == nil || dev != nil {
		t.Fatalf("Manager.Get() after GpuFailDevices = %v, %v; want an error", dev, err)
	}
}
