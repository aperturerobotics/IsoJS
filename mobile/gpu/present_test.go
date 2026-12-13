package gpu

import (
	"errors"
	"sync"
	"testing"
	"time"

	basegpu "github.com/aperturerobotics/isojs/gpu"
)

type mockTex struct {
	w, h uint32
	fmt  string
}

func (t mockTex) Width() uint32  { return t.w }
func (t mockTex) Height() uint32 { return t.h }
func (t mockTex) Format() string { return t.fmt }

type mockEncoder struct {
	copies *int
	blits  *int
}

func (e *mockEncoder) CopyTexture(_, _ PresentTexture, _, _ uint32)     { *e.copies++ }
func (e *mockEncoder) BlitTexture(_, _ PresentTexture, _ string, _ any) { *e.blits++ }
func (e *mockEncoder) Finish() any                                      { return "cmd" }

type mockSurface struct {
	mu          sync.Mutex
	caps        SurfaceCaps
	statuses    []SurfaceStatus
	configCount int
	presentCh   chan struct{}
	lastCfg     SurfaceConfig
}

func (s *mockSurface) Capabilities() SurfaceCaps { return s.caps }

func (s *mockSurface) Configure(cfg SurfaceConfig) error {
	s.mu.Lock()
	s.configCount++
	s.lastCfg = cfg
	s.mu.Unlock()
	return nil
}

func (s *mockSurface) GetCurrentTexture() (PresentTexture, SurfaceStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := SurfaceSuccess
	if len(s.statuses) > 0 {
		status = s.statuses[0]
		s.statuses = s.statuses[1:]
	}
	return mockTex{w: s.lastCfg.Width, h: s.lastCfg.Height, fmt: s.lastCfg.Format}, status
}

func (s *mockSurface) Present(_ PresentTexture) {
	if s.presentCh != nil {
		select {
		case s.presentCh <- struct{}{}:
		default:
		}
	}
}

type mockDevice struct {
	mu            sync.Mutex
	maxDim        uint32
	surf          *mockSurface
	copies        int
	blits         int
	pipelineCount int
	lost          bool
}

func (d *mockDevice) MaxTextureDimension2D() uint32                       { return d.maxDim }
func (d *mockDevice) CreateSurface(_ *GpuSurface) (PresentSurface, error) { return d.surf, nil }
func (d *mockDevice) CreateBlitPipeline(_ string) any {
	d.mu.Lock()
	d.pipelineCount++
	d.mu.Unlock()
	return struct{}{}
}
func (d *mockDevice) CreateEncoder() PresentEncoder {
	return &mockEncoder{copies: &d.copies, blits: &d.blits}
}
func (d *mockDevice) Submit(_ any) {}
func (d *mockDevice) IsLost() bool { return d.lost }

func TestSurfaceConstructorsAndPlatformChecks(t *testing.T) {
	// Zero pointers and wrong-OS constructors must return client failures.
	if _, err := metalLayerForOS(0, "darwin", nil); err == nil {
		t.Fatal("expected error for zero metal layer")
	}
	if _, err := metalLayerForOS(1, "linux", nil); err == nil {
		t.Fatal("expected error for metal layer on linux")
	}
	if _, err := androidWindowForOS(0, "android", nil); err == nil {
		t.Fatal("expected error for zero android window")
	}
	if _, err := androidWindowForOS(1, "darwin", nil); err == nil {
		t.Fatal("expected error for android window on darwin")
	}

	// Valid surface retains pointer and invokes release callback once on Close.
	released := 0
	s, err := metalLayerForOS(0x1234, "darwin", func(_ uintptr) { released++ })
	if err != nil {
		t.Fatalf("metalLayerForOS failed: %v", err)
	}
	if ptr, ok := s.Layer(); !ok || ptr != 0x1234 {
		t.Fatalf("Layer = (%#x, %v)", ptr, ok)
	}
	s.Close()
	s.Close()
	if released != 1 {
		t.Fatalf("expected 1 release, got %d", released)
	}
}

func TestAttachedPresentCopyBlitOutdatedAndClamp(t *testing.T) {
	// Verify copy fast path, blit fallback, outdated retry, and dimension clamping.
	ms := &mockSurface{
		caps: SurfaceCaps{
			Formats:    []string{"bgra8unorm"},
			AlphaModes: []CompositeAlphaMode{AlphaModeOpaque, AlphaModePostMultiplied},
			CopyDst:    true,
		},
		statuses: []SurfaceStatus{SurfaceOutdated, SurfaceSuccess},
	}
	md := &mockDevice{maxDim: 1024, surf: ms}
	dev := &Dev{Generation: 1, Format: "bgra8unorm", Device: md}
	native, _ := metalLayerForOS(0x100, "darwin", nil)

	att := NewAttached(native, 2048, 1024)
	var blit Blit
	frame := &Frame{Texture: mockTex{w: 1024, h: 512, fmt: "bgra8unorm"}, Alpha: basegpu.AlphaPremultiplied, Dev: dev}

	// First present hits Outdated, reconfigures, retries, and takes the copy fast path.
	shown, err := att.Present(frame, &blit)
	if err != nil || shown != ShownYes {
		t.Fatalf("Present = (%v, %v)", shown, err)
	}
	if ms.lastCfg.Width != 1024 || ms.lastCfg.Height != 512 {
		t.Fatalf("expected clamped 1024x512, got %dx%d", ms.lastCfg.Width, ms.lastCfg.Height)
	}
	if ms.lastCfg.AlphaMode != AlphaModePostMultiplied {
		t.Fatalf("expected PostMultiplied, got %v", ms.lastCfg.AlphaMode)
	}
	if md.copies != 1 || md.blits != 0 {
		t.Fatalf("copies=%d blits=%d", md.copies, md.blits)
	}

	// Changing texture size forces the blit draw path and caches the blit pipeline.
	frame.Texture = mockTex{w: 512, h: 256, fmt: "bgra8unorm"}
	if shown, err := att.Present(frame, &blit); err != nil || shown != ShownYes {
		t.Fatalf("blit Present = (%v, %v)", shown, err)
	}
	if md.blits != 1 || md.pipelineCount != 1 {
		t.Fatalf("blits=%d pipelines=%d", md.blits, md.pipelineCount)
	}
}

func TestSurfacesBackgroundPresenter(t *testing.T) {
	// Publish a frame, attach a surface, wait for background presentation, and Stop cleanly.
	presentCh := make(chan struct{}, 2)
	ms := &mockSurface{
		caps:      SurfaceCaps{Formats: []string{"rgba8unorm"}, AlphaModes: []CompositeAlphaMode{AlphaModeOpaque}, CopyDst: true},
		presentCh: presentCh,
	}
	md := &mockDevice{maxDim: 2048, surf: ms}
	dev := &Dev{Generation: 1, Format: "rgba8unorm", Device: md}
	native, _ := metalLayerForOS(0x200, "darwin", nil)

	surfaces := NewSurfaces()
	surfaces.Publish("main", Frame{Texture: mockTex{w: 100, h: 100, fmt: "rgba8unorm"}, Alpha: basegpu.AlphaOpaque, Dev: dev})
	surfaces.Attach("main", native, 100, 100)

	select {
	case <-presentCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for background present")
	}

	surfaces.Stop()
	if fails := surfaces.Failures(); len(fails) != 0 {
		t.Fatalf("unexpected failures: %+v", fails)
	}
}

type errDevice struct {
	mockDevice
	createErr error
}

func (d *errDevice) CreateSurface(s *GpuSurface) (PresentSurface, error) {
	if d.createErr != nil {
		return nil, d.createErr
	}
	return d.mockDevice.CreateSurface(s)
}

func TestAttachedResizeStatusesAndConfigErrors(t *testing.T) {
	// Exercise zero-size hidden skip, Resize, CreateSurface error, and swapchain statuses.
	native, _ := metalLayerForOS(0x300, "darwin", nil)
	att := NewAttached(native, 0, 0)
	var blit Blit

	devErr := &Dev{Generation: 1, Format: "rgba8unorm", Device: &errDevice{createErr: errors.New("boom")}}
	f := Frame{Texture: mockTex{w: 32, h: 32, fmt: "rgba8unorm"}, Alpha: basegpu.AlphaOpaque, Dev: devErr}
	if shown, err := att.Present(&f, &blit); err != nil || shown != ShownHidden {
		t.Fatalf("zero size expected ShownHidden, got %v / %v", shown, err)
	}

	att.Resize(64, 64)
	if _, err := att.Present(&f, &blit); err == nil {
		t.Fatal("expected CreateSurface error")
	}

	// Cover timeout, occluded, lost, and validation swapchain statuses.
	surf := &mockSurface{
		caps:     SurfaceCaps{Formats: []string{"rgba8unorm"}, AlphaModes: []CompositeAlphaMode{AlphaModeAuto}},
		statuses: []SurfaceStatus{SurfaceTimeout, SurfaceOccluded, SurfaceLost, SurfaceValidation},
	}
	md := &mockDevice{surf: surf, maxDim: 16}
	dev := &Dev{Generation: 1, Format: "rgba8unorm", Device: md}
	f2 := Frame{Texture: mockTex{w: 16, h: 16, fmt: "rgba8unorm"}, Alpha: basegpu.AlphaOpaque, Dev: dev}
	att2 := NewAttached(native, 64, 32)
	if shown, err := att2.Present(&f2, &blit); err != nil || shown != ShownTimeout {
		t.Fatalf("expected ShownTimeout, got %v / %v", shown, err)
	}
	if shown, err := att2.Present(&f2, &blit); err != nil || shown != ShownHidden {
		t.Fatalf("expected ShownHidden on occluded, got %v / %v", shown, err)
	}
	if _, err := att2.Present(&f2, &blit); err == nil {
		t.Fatal("expected error when SurfaceLost retries into SurfaceValidation")
	}

	// Cover buildSurfaceConfig error paths and selectAlphaMode fallback.
	if _, err := buildSurfaceConfig(SurfaceCaps{}, dev, 10, 10, basegpu.AlphaOpaque); err == nil {
		t.Fatal("expected error for empty formats")
	}
	if got := selectAlphaMode([]CompositeAlphaMode{AlphaModeInherit}, basegpu.AlphaOpaque); got != AlphaModeInherit {
		t.Fatalf("expected first mode fallback, got %v", got)
	}
	if w, h := clampDimensions(0, 10, 0); w != 1 || h != 1 {
		t.Fatalf("unexpected clampDimensions: %d x %d", w, h)
	}
	if w, h := clampDimensions(10, 200, 100); w != 5 || h != 100 {
		t.Fatalf("unexpected height-clamped dimensions: %d x %d", w, h)
	}
}

func TestSurfacesReattachDetachFailureAndSurfaceHandles(t *testing.T) {
	// Exercise Surfaces re-attach, resize, Detach, failure recording, and stop-after-stop.
	failDev := &Dev{Generation: 1, Format: "rgba8unorm", Device: &errDevice{createErr: errors.New("no surface")}}
	native1, _ := metalLayerForOS(0x400, "darwin", nil)
	native2, _ := metalLayerForOS(0x500, "darwin", nil)

	surfaces := NewSurfaces()
	surfaces.Attach("main", native1, 32, 32)
	surfaces.Attach("main", native1, 64, 64)
	surfaces.Attach("main", native2, 64, 64)
	surfaces.Publish("main", Frame{Texture: mockTex{w: 64, h: 64, fmt: "rgba8unorm"}, Alpha: basegpu.AlphaOpaque, Dev: failDev})

	var fails []PresentFailure
	deadline := time.Now().Add(2 * time.Second)
	for len(fails) == 0 && time.Now().Before(deadline) {
		fails = surfaces.Failures()
		if len(fails) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if len(fails) == 0 {
		t.Fatal("expected recorded present failure")
	}

	// Detach and Stop should clean up and ignore subsequent calls.
	surfaces.Detach("main")
	surfaces.Detach("missing")
	surfaces.Stop()
	surfaces.Stop()
	surfaces.Attach("after-stop", native1, 16, 16)
	surfaces.Publish("after-stop", Frame{Texture: mockTex{w: 16, h: 16, fmt: "rgba8unorm"}, Dev: failDev})

	// Cover platform surface constructors, Window(), and GpuFailure.Error().
	if s, err := MetalLayer(0x600); err == nil {
		defer s.Close()
		if _, ok := s.Window(); ok {
			t.Fatal("metal layer should not report Window()")
		}
	}
	if _, err := AndroidWindow(0); err == nil || err.Error() == "" {
		t.Fatal("expected non-empty error for zero AndroidWindow")
	}
	win, err := androidWindowForOS(0x700, "android", nil)
	if err != nil {
		t.Fatalf("unexpected androidWindowForOS error: %v", err)
	}

	// Check Window/Layer accessors and ClampSize bounds.
	if ptr, ok := win.Window(); !ok || ptr != 0x700 {
		t.Fatalf("expected window 0x700, got %x (%v)", ptr, ok)
	}
	if _, ok := win.Layer(); ok {
		t.Fatal("android window should not report Layer()")
	}
	win.Close()
	if _, ok := win.Window(); ok {
		t.Fatal("closed window should return false")
	}
	if w, h := ClampSize(0, 0); w != 1 || h != 1 {
		t.Fatalf("unexpected ClampSize(0,0): %d x %d", w, h)
	}
	if w, h := ClampSize(MaxCanvasDimension+10, MaxCanvasDimension+20); w != MaxCanvasDimension || h != MaxCanvasDimension {
		t.Fatalf("unexpected ClampSize max: %d x %d", w, h)
	}
}
