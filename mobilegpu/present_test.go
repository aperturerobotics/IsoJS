package mobilegpu

import (
	"sync"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/gpu"
	"github.com/aperturerobotics/isojs/mobilegpu/wgpu"
)

type mockScope struct{}

func (mockScope) Pop() *wgpu.DeviceError { return nil }

type mockTexView struct{}

func (mockTexView) TextureViewMarker() {}

type mockTex struct {
	size   wgpu.Extent3D
	format wgpu.TextureFormat
}

func (t *mockTex) Size() wgpu.Extent3D                               { return t.size }
func (t *mockTex) Format() wgpu.TextureFormat                        { return t.format }
func (t *mockTex) CreateView(_ wgpu.ViewDescriptor) wgpu.TextureView { return mockTexView{} }
func (t *mockTex) Destroy()                                          {}

type mockPass struct {
	draws *int
}

func (p *mockPass) SetPipeline(_ wgpu.RenderPipeline)                             {}
func (p *mockPass) SetBindGroup(_ uint32, _ wgpu.BindGroup, _ []uint32)           {}
func (p *mockPass) SetVertexBuffer(_ uint32, _ wgpu.Buffer, _, _ uint64)          {}
func (p *mockPass) SetIndexBuffer(_ wgpu.Buffer, _ wgpu.IndexFormat, _, _ uint64) {}
func (p *mockPass) SetViewport(_, _, _, _, _, _ float32)                          {}
func (p *mockPass) SetScissorRect(_, _, _, _ uint32)                              {}
func (p *mockPass) Draw(_, _, _, _ uint32)                                        { *p.draws++ }
func (p *mockPass) DrawIndexed(_, _ uint32, _ int32, _, _ uint32)                 {}
func (p *mockPass) End()                                                          {}

type mockEncoder struct {
	copies *int
	draws  *int
}

func (e *mockEncoder) CopyBufferToBuffer(_ wgpu.Buffer, _ uint64, _ wgpu.Buffer, _ uint64, _ uint64) {
}
func (e *mockEncoder) CopyBufferToTexture(_ wgpu.Buffer, _ wgpu.BufferLayout, _ wgpu.TexelCopyTextureInfo, _ wgpu.Extent3D) {
}
func (e *mockEncoder) CopyTextureToTexture(_, _ wgpu.TexelCopyTextureInfo, _ wgpu.Extent3D) {
	*e.copies++
}
func (e *mockEncoder) BeginRenderPass(_ wgpu.RenderPassDescriptor) wgpu.RenderPass {
	return &mockPass{draws: e.draws}
}
func (e *mockEncoder) Finish() wgpu.CommandBuffer { return mockCmdBuf{} }

type mockCmdBuf struct{}

func (mockCmdBuf) CommandBufferMarker() {}

type mockSampler struct{}

func (mockSampler) SamplerMarker() {}

type mockShader struct{}

func (mockShader) ShaderModuleMarker() {}

type mockBGL struct{}

func (mockBGL) BindGroupLayoutMarker() {}

type mockPL struct{}

func (mockPL) PipelineLayoutMarker() {}

type mockPipe struct{}

func (mockPipe) GetBindGroupLayout(_ uint32) wgpu.BindGroupLayout { return mockBGL{} }

type mockBG struct{}

func (mockBG) BindGroupMarker() {}

type mockDevice struct {
	mu     sync.Mutex
	copies int
	draws  int
}

func (d *mockDevice) PushErrorScope(_ wgpu.ErrorFilter) wgpu.ErrorScope { return mockScope{} }
func (d *mockDevice) CreateBuffer(_ wgpu.BufferDescriptor) wgpu.Buffer  { return nil }
func (d *mockDevice) CreateTexture(desc wgpu.TextureDescriptor) wgpu.Texture {
	return &mockTex{size: desc.Size, format: desc.Format}
}
func (d *mockDevice) CreateSampler(_ wgpu.SamplerDescriptor) wgpu.Sampler { return mockSampler{} }
func (d *mockDevice) CreateShaderModule(_ string) wgpu.ShaderModule       { return mockShader{} }
func (d *mockDevice) CreateBindGroupLayout(_ []wgpu.BindGroupLayoutEntry) wgpu.BindGroupLayout {
	return mockBGL{}
}
func (d *mockDevice) CreatePipelineLayout(_ []wgpu.BindGroupLayout) wgpu.PipelineLayout {
	return mockPL{}
}
func (d *mockDevice) CreateRenderPipeline(_ wgpu.RenderPipelineDescriptor) wgpu.RenderPipeline {
	return mockPipe{}
}
func (d *mockDevice) CreateBindGroup(_ wgpu.BindGroupLayout, _ []wgpu.BindGroupEntry) wgpu.BindGroup {
	return mockBG{}
}
func (d *mockDevice) CreateCommandEncoder() wgpu.CommandEncoder {
	return &mockEncoder{copies: &d.copies, draws: &d.draws}
}

type mockQueue struct {
	mu      sync.Mutex
	submits int
}

func (q *mockQueue) WriteBuffer(_ wgpu.Buffer, _ uint64, _ []byte) {}
func (q *mockQueue) WriteTexture(_ wgpu.TexelCopyTextureInfo, _ []byte, _ wgpu.BufferLayout, _ wgpu.Extent3D) {
}
func (q *mockQueue) Submit(_ []wgpu.CommandBuffer) {
	q.mu.Lock()
	q.submits++
	q.mu.Unlock()
}

type mockSurface struct {
	mu        sync.Mutex
	caps      SurfaceCapabilities
	configs   []SurfaceConfig
	statuses  []SurfaceTextureStatus
	presented int
	closed    bool
}

func (s *mockSurface) Capabilities() SurfaceCapabilities { return s.caps }
func (s *mockSurface) Configure(cfg SurfaceConfig) {
	s.mu.Lock()
	s.configs = append(s.configs, cfg)
	s.mu.Unlock()
}
func (s *mockSurface) GetCurrentTexture() (SurfaceTextureStatus, *SurfaceTexture) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := SurfaceTextureSuccess
	if len(s.statuses) > 0 {
		status = s.statuses[0]
		s.statuses = s.statuses[1:]
	}
	if status == SurfaceTextureSuccess || status == SurfaceTextureSuboptimal {
		cfg := s.configs[len(s.configs)-1]
		return status, &SurfaceTexture{
			Texture: &mockTex{
				size:   wgpu.Extent3D{Width: cfg.Width, Height: cfg.Height, DepthOrArrayLayers: 1},
				format: cfg.Format,
			},
		}
	}
	return status, nil
}
func (s *mockSurface) Present(_ *SurfaceTexture) {
	s.mu.Lock()
	s.presented++
	s.mu.Unlock()
}
func (s *mockSurface) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

type mockFactory struct {
	surface *mockSurface
}

type errFactory struct{ err error }

func (f errFactory) CreateSurface(_ *GpuSurface) (SurfaceBackend, error) {
	return nil, f.err
}

func (f *mockFactory) CreateSurface(_ *GpuSurface) (SurfaceBackend, error) {
	return f.surface, nil
}

type staticProvider struct{ dev *Dev }

func (p staticProvider) Current() *Dev { return p.dev }

func TestSurfaceConstructorsAndLifecycle(t *testing.T) {
	if _, err := MetalLayer(0); err == nil {
		t.Fatalf("expected error for null CAMetalLayer")
	}
	if _, err := AndroidWindow(0); err == nil {
		t.Fatalf("expected error for null ANativeWindow")
	}
	if !isAndroidPlatform {
		if _, err := AndroidWindow(1234); err == nil {
			t.Fatalf("expected error for ANativeWindow off Android")
		}
	}

	// Override Apple retain/release hooks to verify lifecycle without dereferencing a fake CF object.
	if isApplePlatform {
		retained, released := 0, 0
		metalHooksMu.Lock()
		origRetain, origRelease := retainMetalLayer, releaseMetalLayer
		retainMetalLayer = func(uintptr) { retained++ }
		releaseMetalLayer = func(uintptr) { released++ }
		metalHooksMu.Unlock()
		defer func() {
			metalHooksMu.Lock()
			retainMetalLayer, releaseMetalLayer = origRetain, origRelease
			metalHooksMu.Unlock()
		}()

		surf, err := MetalLayer(0x1234)
		if err != nil {
			t.Fatalf("unexpected MetalLayer error: %v", err)
		}
		if ptr, ok := surf.Layer(); !ok || ptr != 0x1234 {
			t.Fatalf("Layer() = (%x, %v), want (0x1234, true)", ptr, ok)
		}
		surf.Close()
		surf.Close()
		if retained != 1 || released != 1 {
			t.Fatalf("expected retain=1 release=1, got %d/%d", retained, released)
		}
	}
}

func TestAttachedPresentCopyBlitOutdatedAndClamp(t *testing.T) {
	devMock := &mockDevice{}
	queueMock := &mockQueue{}
	surfMock := &mockSurface{
		caps: SurfaceCapabilities{
			Formats:    []wgpu.TextureFormat{wgpu.FormatBGRA8Unorm},
			AlphaModes: []CompositeAlphaMode{CompositeAlphaPreMultiplied, CompositeAlphaOpaque},
			Usages:     SurfaceUsageRenderAttachment | SurfaceUsageCopyDst,
		},
		statuses: []SurfaceTextureStatus{SurfaceTextureOutdated, SurfaceTextureSuccess, SurfaceTextureSuccess},
	}
	dev := &Dev{
		Generation:            1,
		Format:                wgpu.FormatBGRA8Unorm,
		MaxTextureDimension2D: 256,
		Device:                devMock,
		Queue:                 queueMock,
		Factory:               &mockFactory{surface: surfMock},
	}

	att := NewAttached(&GpuSurface{}, 0, 0)
	var blit Blit
	frame := &Frame{
		Texture: &mockTex{size: wgpu.Extent3D{Width: 128, Height: 128, DepthOrArrayLayers: 1}, format: wgpu.FormatBGRA8Unorm},
		Alpha:   gpu.AlphaPremultiplied,
		Dev:     dev,
	}

	// Zero size reports Hidden without configuring.
	if shown, err := att.Present(frame, &blit); err != nil || shown != ShownHidden {
		t.Fatalf("expected Hidden for 0x0, got (%v, %v)", shown, err)
	}

	// Same size + format + COPY_DST copies directly; Outdated retries once.
	att.Resize(128, 128)
	if shown, err := att.Present(frame, &blit); err != nil || shown != ShownYes {
		t.Fatalf("expected ShownYes after Outdated retry, got (%v, %v)", shown, err)
	}
	if devMock.copies != 1 || devMock.draws != 0 {
		t.Fatalf("expected 1 copy and 0 blit draws, got copies=%d draws=%d", devMock.copies, devMock.draws)
	}

	// Larger than MaxTextureDimension2D clamps aspect ratio (512x256 -> 256x128) and uses blit.
	att.Resize(512, 256)
	if shown, err := att.Present(frame, &blit); err != nil || shown != ShownYes {
		t.Fatalf("expected ShownYes for scaled blit, got (%v, %v)", shown, err)
	}
	lastCfg := surfMock.configs[len(surfMock.configs)-1]
	if lastCfg.Width != 256 || lastCfg.Height != 128 {
		t.Fatalf("expected clamped 256x128, got %dx%d", lastCfg.Width, lastCfg.Height)
	}
	if devMock.draws != 1 {
		t.Fatalf("expected 1 blit draw, got %d", devMock.draws)
	}
}

func TestSurfacesAsyncLoopAndStop(t *testing.T) {
	devMock := &mockDevice{}
	queueMock := &mockQueue{}
	surfMock := &mockSurface{
		caps: SurfaceCapabilities{
			Formats:    []wgpu.TextureFormat{wgpu.FormatRGBA8Unorm},
			AlphaModes: []CompositeAlphaMode{CompositeAlphaOpaque},
			Usages:     SurfaceUsageRenderAttachment | SurfaceUsageCopyDst,
		},
	}
	dev := &Dev{
		Generation:            1,
		Format:                wgpu.FormatRGBA8Unorm,
		MaxTextureDimension2D: 1024,
		Device:                devMock,
		Queue:                 queueMock,
		Factory:               &mockFactory{surface: surfMock},
	}

	surfaces := NewSurfaces(staticProvider{dev: dev})
	surfaces.Attach("main", &GpuSurface{}, 64, 64)
	surfaces.Frame("main", Frame{
		Texture: &mockTex{size: wgpu.Extent3D{Width: 64, Height: 64, DepthOrArrayLayers: 1}, format: wgpu.FormatRGBA8Unorm},
		Alpha:   gpu.AlphaOpaque,
		Dev:     dev,
	})

	deadline := time.Now().Add(time.Second)
	for surfaces.Stats().PresentedCount == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if surfaces.Stats().PresentedCount == 0 {
		t.Fatalf("expected async presenter to present at least one frame")
	}
	surfaces.Stop()
	if len(surfaces.Failures()) != 0 {
		t.Fatalf("unexpected failures: %+v", surfaces.Failures())
	}
}

func TestMobileGPUErrorStatusDetachClearAndSurfaceHandles(t *testing.T) {
	// Exercise GpuFailure.Error, AndroidWindow, Window/Layer accessors, and Close.
	if f := ClientFailure("bad handle"); f.Error() != "bad handle" {
		t.Fatalf("unexpected ClientFailure.Error: %q", f.Error())
	}
	if _, err := AndroidWindow(0); err == nil {
		t.Fatal("expected error for zero AndroidWindow")
	}
	if _, err := AndroidWindow(0x100); err == nil {
		t.Fatal("expected error for AndroidWindow on non-android")
	}
	var nilSurf *GpuSurface
	if _, ok := nilSurf.Layer(); ok {
		t.Fatal("nil surface Layer should be false")
	}
	if _, ok := nilSurf.Window(); ok {
		t.Fatal("nil surface Window should be false")
	}
	nilSurf.Close()

	win := &GpuSurface{kind: nativeAndroidWindow}
	win.ptr.Store(0x200)
	if ptr, ok := win.Window(); !ok || ptr != 0x200 {
		t.Fatalf("expected window 0x200, got %x (%v)", ptr, ok)
	}
	if _, ok := win.Layer(); ok {
		t.Fatal("window surface should not report Layer")
	}
	win.Close()
	if _, ok := win.Window(); ok {
		t.Fatal("closed window should return false")
	}

	// Exercise Attached Present error statuses, device lost check, and configure errors.
	devMock := &mockDevice{}
	queueMock := &mockQueue{}
	surfMock := &mockSurface{
		caps: SurfaceCapabilities{
			Formats:    []wgpu.TextureFormat{wgpu.FormatRGBA8Unorm},
			AlphaModes: []CompositeAlphaMode{CompositeAlphaInherit},
			Usages:     SurfaceUsageRenderAttachment,
		},
		statuses: []SurfaceTextureStatus{SurfaceTextureTimeout, SurfaceTextureOccluded, SurfaceTextureLost, SurfaceTextureValidation},
	}
	dev := &Dev{
		Generation:            1,
		Format:                wgpu.FormatRGBA8Unorm,
		MaxTextureDimension2D: 64,
		Device:                devMock,
		Queue:                 queueMock,
		Factory:               &mockFactory{surface: surfMock},
	}
	att := NewAttached(&GpuSurface{}, 32, 128)
	var blit Blit
	frame := &Frame{
		Texture: &mockTex{size: wgpu.Extent3D{Width: 32, Height: 64, DepthOrArrayLayers: 1}, format: wgpu.FormatRGBA8Unorm},
		Alpha:   gpu.AlphaOpaque,
		Dev:     dev,
	}

	// Verify timeout, occluded, lost->validation error, and alpha fallback.
	if shown, err := att.Present(frame, &blit); err != nil || shown != ShownTimeout {
		t.Fatalf("expected ShownTimeout, got %v / %v", shown, err)
	}
	if shown, err := att.Present(frame, &blit); err != nil || shown != ShownHidden {
		t.Fatalf("expected ShownHidden on occluded, got %v / %v", shown, err)
	}
	if _, err := att.Present(frame, &blit); err == nil {
		t.Fatal("expected error when SurfaceStatusLost retries into validation error")
	}
	if got := selectAlphaMode([]CompositeAlphaMode{CompositeAlphaInherit}, gpu.AlphaOpaque); got != CompositeAlphaInherit {
		t.Fatalf("expected fallback alpha mode, got %v", got)
	}
	att.Close()

	// Exercise Surfaces re-attach, failure recording, Detach, and Clear.
	badDev := &Dev{Generation: 1, Format: wgpu.FormatRGBA8Unorm, Device: devMock, Queue: queueMock, Factory: errFactory{err: ClientFailure("factory failed")}}
	surfaces := NewSurfaces(staticProvider{dev: badDev})
	surfaces.Attach("s1", &GpuSurface{}, 32, 32)
	surfaces.Attach("s1", &GpuSurface{}, 64, 64)
	surfaces.Frame("s1", Frame{
		Texture: &mockTex{size: wgpu.Extent3D{Width: 32, Height: 32, DepthOrArrayLayers: 1}, format: wgpu.FormatRGBA8Unorm},
		Alpha:   gpu.AlphaOpaque,
		Dev:     badDev,
	})
	var fails []PresentFailure
	deadline := time.Now().Add(time.Second)
	for len(fails) == 0 && time.Now().Before(deadline) {
		fails = surfaces.Failures()
		if len(fails) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if len(fails) == 0 {
		t.Fatal("expected recorded present failure")
	}

	// Detach, Clear, and Stop should cleanly tear down slots.
	surfaces.Detach("s1")
	surfaces.Clear()
	surfaces.Stop()
}
