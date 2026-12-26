package mobile

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

func fieldKeys(v core.HostValue) []string {
	keys := make([]string, 0, len(v.Object))
	for _, f := range v.Object {
		keys = append(keys, f.Key)
	}
	return keys
}

func TestFrameMessageFull(t *testing.T) {
	msg := FrameMessage(Frame{
		T: 12.345678901, DT: 0.016667, Width: 347.5, Height: 460, Scale: 2.625,
		Pointer: &Pointer{X: 10.25, Y: 200, Down: true},
		Dark:    true, Fullscreen: false,
		Close: &CloseRect{X: 300, Y: 8.5, Width: 44, Height: 44},
	})
	if msg.Kind != core.KindObject || !reflect.DeepEqual(fieldKeys(msg), []string{"type", "frame"}) {
		t.Fatalf("envelope = %+v", msg)
	}
	if typ, _ := msg.Get("type"); typ.Kind != core.KindString || typ.Str != "frame" {
		t.Fatalf("type = %+v", typ)
	}
	frame, _ := msg.Get("frame")
	want := []string{"t", "dt", "width", "height", "scale", "pointer", "dark", "fullscreen", "close"}
	if !reflect.DeepEqual(fieldKeys(frame), want) {
		t.Fatalf("frame keys = %v", fieldKeys(frame))
	}
	nums := map[string]float64{"t": 12.345678901, "dt": 0.016667, "width": 347.5, "height": 460, "scale": 2.625}
	for k, n := range nums {
		if v, _ := frame.Get(k); v.Kind != core.KindNumber || v.Number != n {
			t.Fatalf("%s = %+v", k, v)
		}
	}
	if v, _ := frame.Get("dark"); v.Kind != core.KindBool || !v.Bool {
		t.Fatalf("dark = %+v", v)
	}
	if v, _ := frame.Get("fullscreen"); v.Kind != core.KindBool || v.Bool {
		t.Fatalf("fullscreen = %+v", v)
	}
	pointer, _ := frame.Get("pointer")
	if !reflect.DeepEqual(fieldKeys(pointer), []string{"x", "y", "down"}) {
		t.Fatalf("pointer = %+v", pointer)
	}
	if x, _ := pointer.Get("x"); x.Number != 10.25 {
		t.Fatalf("pointer.x = %+v", x)
	}
	if y, _ := pointer.Get("y"); y.Number != 200 {
		t.Fatalf("pointer.y = %+v", y)
	}
	if d, _ := pointer.Get("down"); d.Kind != core.KindBool || !d.Bool {
		t.Fatalf("pointer.down = %+v", d)
	}
	closeRect, _ := frame.Get("close")
	if !reflect.DeepEqual(fieldKeys(closeRect), []string{"x", "y", "width", "height"}) {
		t.Fatalf("close = %+v", closeRect)
	}
	for k, n := range map[string]float64{"x": 300, "y": 8.5, "width": 44, "height": 44} {
		if v, _ := closeRect.Get(k); v.Kind != core.KindNumber || v.Number != n {
			t.Fatalf("close.%s = %+v", k, v)
		}
	}

	// It is the value the app's JSON for the same frame parses to.
	parsed, err := ParseInput(`{"type":"frame","frame":{"t":12.345678901,"dt":0.016667,"width":347.5,"height":460.0,"scale":2.625,"pointer":{"x":10.25,"y":200.0,"down":true},"dark":true,"fullscreen":false,"close":{"x":300.0,"y":8.5,"width":44.0,"height":44.0}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(msg, parsed) {
		t.Fatalf("message %+v differs from parsed JSON %+v", msg, parsed)
	}
}

func TestFrameMessageBare(t *testing.T) {
	msg := FrameMessage(Frame{Width: 912, Height: 1208, Scale: 2.625})
	frame, _ := msg.Get("frame")
	if p, ok := frame.Get("pointer"); !ok || p.Kind != core.KindNull {
		t.Fatalf("pointer = %+v", p)
	}
	if c, ok := frame.Get("close"); !ok || c.Kind != core.KindNull {
		t.Fatalf("close = %+v", c)
	}
	// Pointer up stays an object with down false.
	up := FrameMessage(Frame{Pointer: &Pointer{X: -1, Y: 0}})
	f, _ := up.Get("frame")
	p, _ := f.Get("pointer")
	if d, _ := p.Get("down"); d.Kind != core.KindBool || d.Bool {
		t.Fatalf("pointer.down = %+v", d)
	}
	parsed, err := ParseInput(`{"type":"frame","frame":{"t":0,"dt":0,"width":912,"height":1208,"scale":2.625,"pointer":null,"dark":false,"fullscreen":false,"close":null}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(msg, parsed) {
		t.Fatalf("message %+v differs from parsed JSON %+v", msg, parsed)
	}
}

func TestLiveFramesWithoutRun(t *testing.T) {
	frames := AdoptLiveFrames(nil)
	if frames.Send(Frame{T: 1}) != 1 {
		t.Fatal("Send without a run succeeded")
	}
	frames.Close()
	frames.Close()
	if frames.Send(Frame{T: 1}) != 1 {
		t.Fatal("Send after Close succeeded")
	}
}

func TestLiveFramesDeliverInOrder(t *testing.T) {
	release := make(chan struct{})
	withStubEngine(t, blockingEngine(release, nil))
	prog, err := NewProgram("return __input();", "__input")
	if err != nil {
		t.Fatalf("NewProgram failed: %v", err)
	}
	handler := newPostsHandler()
	live, err := prog.StartLive("{}", handler, LiveOptions{}, nil, nil)
	if err != nil {
		t.Fatalf("StartLive failed: %v", err)
	}
	frames := AdoptLiveFrames(live)
	if frames.run.Load() != live {
		t.Fatal("AdoptLiveFrames did not bind the run")
	}

	// Concurrent senders are safe while the run lives.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if frames.Send(Frame{T: float64(i)}) != 0 {
				t.Errorf("Send %d failed", i)
			}
		}(i)
	}
	wg.Wait()

	close(release)
	live.Wait()
	<-handler.exited
	if frames.Send(Frame{}) != 1 {
		t.Fatal("Send succeeded after the run ended")
	}
	var psErr *IsoJSError
	if err := live.DeliverValue(FrameMessage(Frame{})); !errors.As(err, &psErr) || psErr.Kind != ErrorInvalidState {
		t.Fatalf("DeliverValue after end = %v", err)
	}
	frames.Close()
	frames.Close()
	if frames.run.Load() != nil || frames.Send(Frame{}) != 1 {
		t.Fatal("Close did not release the run")
	}
}
