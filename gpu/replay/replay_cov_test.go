package replay

import (
	"math"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/gpu"
)

func TestChecksLifecycleAndBatch(t *testing.T) {
	c := NewChecks()
	if c.Last() != 0 {
		t.Fatalf("expected Last 0, got %d", c.Last())
	}
	c.Made(5)
	if c.Last() != 5 {
		t.Fatalf("expected Last 5, got %d", c.Last())
	}
	c.Made(3)
	if c.Last() != 5 {
		t.Fatalf("Made should not decrease Last, got %d", c.Last())
	}
	c.EndFrame()

	ops := []CheckOp{
		{Op: "createBuffer", Handle: 6, Size: 128},
		{Op: "createTexture", Handle: 7, Size: 256},
		{Op: "useHandle", Handle: 6},
		{Op: "context", Key: "main"},
		{Op: "beginRenderPass", Key: "main", Targets: []string{"hud", "main"}},
	}
	rendered := c.Rendered(ops)
	if len(rendered) != 2 || rendered[0] != "hud" || rendered[1] != "main" {
		t.Fatalf("unexpected rendered: %v", rendered)
	}
	if fail := c.Batch(ops, 100, func(k string) bool { return k == "main" }); fail != nil {
		t.Fatalf("unexpected batch failure: %+v", fail)
	}
	if c.Resources != 384 || c.Last() != 7 {
		t.Fatalf("resources=%d last=%d", c.Resources, c.Last())
	}

	if fail := c.Batch([]CheckOp{{Op: "context", Key: "missing"}}, 0, func(string) bool { return false }); fail == nil || fail.kind != checkFailMessage {
		t.Fatalf("expected unknown canvas failure, got %+v", fail)
	}
	if fail := c.Batch([]CheckOp{{Op: "createBuffer", Handle: 8, Size: gpu.MaxBufferSize + 1}}, 0, func(string) bool { return true }); fail == nil || fail.kind != checkFailMessage {
		t.Fatalf("expected oversized buffer failure, got %+v", fail)
	}
	if fail := c.Batch([]CheckOp{{Op: "destroy", Handle: 6}}, 0, func(string) bool { return true }); fail != nil {
		t.Fatalf("unexpected destroy failure: %+v", fail)
	}
	if c.Resources != 256 {
		t.Fatalf("expected resources 256, got %d", c.Resources)
	}
	if fail := c.Batch([]CheckOp{{Op: "writeBuffer", Handle: 99}}, 0, func(string) bool { return true }); fail == nil || fail.kind != checkFailMessage {
		t.Fatalf("expected missing handle failure, got %+v", fail)
	}
	c.Lost()
	if c.Resources != 0 {
		t.Fatalf("expected 0 resources after Lost, got %d", c.Resources)
	}
	if fail := c.Batch([]CheckOp{{Op: "destroy", Handle: 7}}, 0, func(string) bool { return true }); fail == nil || fail.kind != checkFailStale {
		t.Fatalf("expected stale failure on destroy, got %+v", fail)
	}
	if fail := c.Batch([]CheckOp{{Op: "useHandle", Handle: 7}}, 0, func(string) bool { return true }); fail == nil || fail.kind != checkFailStale {
		t.Fatalf("expected stale failure on useHandle, got %+v", fail)
	}
}

func TestTypesFromJSONAndObjAccessors(t *testing.T) {
	if _, err := FromJSON([]byte("{bad")); err == nil {
		t.Fatal("expected JSON error")
	}
	arg, err := FromJSON([]byte("{\"n\":null,\"b\":true,\"f\":3.5,\"u\":42,\"s\":\"ok\",\"arr\":[1,2,3],\"sub\":{\"x\":1}}"))
	if err != nil {
		t.Fatalf("FromJSON failed: %v", err)
	}
	if fromAny(struct{}{}).Kind != ArgNull {
		t.Fatal("unknown type should become null")
	}
	if NullArg().Kind != ArgNull || !BoolArg(true).Bool {
		t.Fatal("NullArg/BoolArg mismatch")
	}

	o, err := objOf(&arg, "root")
	if err != nil {
		t.Fatalf("objOf failed: %v", err)
	}
	if !o.Has("b") || o.Has("absent") {
		t.Fatal("Has mismatch")
	}
	if v, err := o.Bool("b", false); err != nil || !v {
		t.Fatalf("Bool failed: %v %v", v, err)
	}
	if v, err := o.Bool("n", true); err != nil || !v {
		t.Fatalf("Bool default failed: %v %v", v, err)
	}
	if _, err := o.Bool("s", false); err == nil {
		t.Fatal("expected Bool type error")
	}
	if v, err := o.F64("f", 0); err != nil || v != 3.5 {
		t.Fatalf("F64 failed: %v %v", v, err)
	}
	if v, err := o.F64("n", 9.5); err != nil || v != 9.5 {
		t.Fatalf("F64 default failed: %v %v", v, err)
	}
	if v, err := o.U32("u", 0); err != nil || v != 42 {
		t.Fatalf("U32 failed: %v %v", v, err)
	}
	if v, err := o.U32("n", 7); err != nil || v != 7 {
		t.Fatalf("U32 default failed: %v %v", v, err)
	}
	if v, err := o.U64("u", 0); err != nil || v != 42 {
		t.Fatalf("U64 failed: %v %v", v, err)
	}
	if v, err := o.U64("n", 8); err != nil || v != 8 {
		t.Fatalf("U64 default failed: %v %v", v, err)
	}
	if _, err := o.List("s"); err == nil {
		t.Fatal("expected List type error")
	}
	if list, err := o.List("n"); err != nil || list != nil {
		t.Fatalf("expected nil list for null: %v %v", list, err)
	}
	if sub, err := o.Obj("sub"); err != nil || sub == nil {
		t.Fatalf("Obj failed: %v %v", sub, err)
	}
	if sub, err := o.Obj("n"); err != nil || sub != nil {
		t.Fatalf("Obj null failed: %v %v", sub, err)
	}
	if _, err := o.Obj("s"); err == nil {
		t.Fatal("expected Obj type error")
	}
	if _, _, err := o.Str("u"); err == nil {
		t.Fatal("expected Str type error")
	}

	parseEnum := func(s string) (int, bool) {
		if s == "ok" {
			return 1, true
		}
		return 0, false
	}
	if v, err := Enumeration(o, "s", 0, parseEnum); err != nil || v != 1 {
		t.Fatalf("Enumeration failed: %v %v", v, err)
	}
	if _, err := Enumeration(Obj{fields: map[string]Arg{"s": StrArg("bad")}}, "s", 0, parseEnum); err == nil {
		t.Fatal("expected invalid enum error")
	}

	if !strings.Contains(failMissing(9).Error(), "no handle 9") {
		t.Fatal("failMissing error mismatch")
	}
	nan := NumArg(math.NaN())
	if _, err := numOf(&nan, "x"); err == nil {
		t.Fatal("expected NaN error")
	}
	neg := NumArg(-1)
	if _, err := u32Of(&neg, "x"); err == nil {
		t.Fatal("expected negative u32 error")
	}
	if _, err := u64Of(&neg, "x"); err == nil {
		t.Fatal("expected negative u64 error")
	}
	if p, err := optU32(nil, "x"); err != nil || p != nil {
		t.Fatalf("optU32 nil failed: %v %v", p, err)
	}
	v5 := NumArg(5)
	if p, err := optU32(&v5, "x"); err != nil || p == nil || *p != 5 {
		t.Fatalf("optU32 valid failed: %v %v", p, err)
	}
	if _, err := optU32(&neg, "x"); err == nil {
		t.Fatal("expected optU32 error")
	}
	if _, err := listOf(&v5, "x"); err == nil {
		t.Fatal("expected listOf error")
	}
	if tri, err := tripleOf(nil, "x", 1); err != nil || tri != [3]uint32{1, 1, 1} {
		t.Fatalf("tripleOf nil failed: %v %v", tri, err)
	}
	tArg := ListArg(NumArg(2), NumArg(3), NumArg(4))
	if tri, err := tripleOf(&tArg, "x", 1); err != nil || tri != [3]uint32{2, 3, 4} {
		t.Fatalf("tripleOf valid failed: %v %v", tri, err)
	}
}

func TestReplayAllOpsAndPassCommands(t *testing.T) {
	dev := &fakeDevice{scopeErrs: map[ErrorKind]*ReplayError{}}
	q := &fakeQueue{}
	g := New(dev, q)
	g.SetCanvasSize("main", 320, 240)

	ops := []Arg{
		ListArg(StrArg("context"), NumArg(1), StrArg("main"), StrArg("bgra8unorm"), StrArg("opaque")),
		ListArg(StrArg("texture"), NumArg(2), NumArg(64), NumArg(64), NumArg(1), StrArg("rgba8unorm"), NumArg(1), NumArg(1), NumArg(1)),
		ListArg(StrArg("texture"), NumArg(3), NumArg(64), NumArg(64), NumArg(1), StrArg("rgba8unorm"), NumArg(1), NumArg(1), NumArg(1)),
		ListArg(StrArg("view"), NumArg(4), NumArg(1), MapArg(map[string]Arg{})),
		ListArg(StrArg("view"), NumArg(5), NumArg(2), MapArg(map[string]Arg{})),
		ListArg(StrArg("sampler"), NumArg(6), MapArg(map[string]Arg{})),
		ListArg(StrArg("buffer"), NumArg(7), NumArg(1024), NumArg(1)),
		ListArg(StrArg("buffer"), NumArg(8), NumArg(1024), NumArg(1)),
		ListArg(StrArg("shader"), NumArg(9), StrArg("@vertex fn vs() {} @fragment fn fs() {}")),
		ListArg(StrArg("bindGroupLayout"), NumArg(10), MapArg(map[string]Arg{})),
		ListArg(StrArg("pipelineLayout"), NumArg(11), ListArg(NumArg(10))),
		ListArg(StrArg("renderPipeline"), NumArg(12), MapArg(map[string]Arg{
			"layout":   NumArg(11),
			"vertex":   MapArg(map[string]Arg{"module": NumArg(9)}),
			"fragment": MapArg(map[string]Arg{"module": NumArg(9)}),
		})),
		ListArg(StrArg("autoLayout"), NumArg(13), NumArg(12), NumArg(0)),
		ListArg(StrArg("bindGroup"), NumArg(14), MapArg(map[string]Arg{
			"layout": NumArg(13),
			"entries": ListArg(
				MapArg(map[string]Arg{"binding": NumArg(0), "resource": MapArg(map[string]Arg{"buffer": NumArg(7), "offset": NumArg(256), "size": NumArg(64)})}),
				MapArg(map[string]Arg{"binding": NumArg(1), "resource": MapArg(map[string]Arg{"sampler": NumArg(6)})}),
				MapArg(map[string]Arg{"binding": NumArg(2), "resource": MapArg(map[string]Arg{"view": NumArg(5)})}),
			),
		})),
		ListArg(StrArg("writeTexture"), NumArg(2), NumArg(0), ListArg(NumArg(0), NumArg(0), NumArg(0)), NumArg(0), NumArg(4), NumArg(256), NumArg(1), ListArg(NumArg(1), NumArg(1), NumArg(1))),
		ListArg(StrArg("copyBufferToBuffer"), NumArg(7), NumArg(0), NumArg(8), NumArg(0), NumArg(16)),
		ListArg(StrArg("copyBufferToTexture"), NumArg(7), NumArg(0), NumArg(256), NumArg(1), NumArg(2), NumArg(0), ListArg(NumArg(0), NumArg(0), NumArg(0)), ListArg(NumArg(1), NumArg(1), NumArg(1))),
		ListArg(StrArg("copyTextureToTexture"), NumArg(2), NumArg(0), ListArg(NumArg(0), NumArg(0), NumArg(0)), NumArg(3), NumArg(0), ListArg(NumArg(0), NumArg(0), NumArg(0)), ListArg(NumArg(1), NumArg(1), NumArg(1))),
		ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{
				"view":       NumArg(4),
				"loadOp":     StrArg("clear"),
				"storeOp":    StrArg("store"),
				"clearValue": MapArg(map[string]Arg{"r": NumArg(0.1), "g": NumArg(0.2), "b": NumArg(0.3), "a": NumArg(1.0)}),
			})),
			"depthStencilAttachment": MapArg(map[string]Arg{
				"view":            NumArg(5),
				"depthLoadOp":     StrArg("clear"),
				"depthStoreOp":    StrArg("discard"),
				"depthClearValue": NumArg(1.0),
			}),
		})),
		ListArg(StrArg("setPipeline"), NumArg(12)),
		ListArg(StrArg("setBindGroup"), NumArg(0), NumArg(14), ListArg(NumArg(256))),
		ListArg(StrArg("setVertexBuffer"), NumArg(0), NumArg(7), NumArg(0), NumArg(256)),
		ListArg(StrArg("setIndexBuffer"), NumArg(8), StrArg("uint16"), NumArg(0), NumArg(128)),
		ListArg(StrArg("setViewport"), NumArg(0), NumArg(0), NumArg(320), NumArg(240), NumArg(0), NumArg(1)),
		ListArg(StrArg("setScissorRect"), NumArg(0), NumArg(0), NumArg(320), NumArg(240)),
		ListArg(StrArg("draw"), NumArg(3), NumArg(1), NumArg(0), NumArg(0)),
		ListArg(StrArg("drawIndexed"), NumArg(6), NumArg(1), NumArg(0), NumArg(0), NumArg(0)),
		ListArg(StrArg("end")),
		ListArg(StrArg("submit")),
		ListArg(StrArg("destroy"), NumArg(7)),
		ListArg(StrArg("destroy"), NumArg(2)),
	}
	if err := g.Replay(ops, []byte{1, 2, 3, 4}); err != nil {
		t.Fatalf("Replay failed: %v", err)
	}
	if g.LastHandle() != 14 {
		t.Fatalf("expected LastHandle 14, got %d", g.LastHandle())
	}
	if g.Canvas("missing") != nil {
		t.Fatal("expected nil for missing canvas")
	}
	g.EndFrame()
	if !g.Canvas("main").Fresh {
		t.Fatal("expected main canvas Fresh after EndFrame")
	}
	g.StopCanvas("main")
	if _, ok := g.stopped["main"]; !ok {
		t.Fatal("expected main canvas marked stopped after StopCanvas")
	}
}

func TestReplayErrorPaths(t *testing.T) {
	dev := &fakeDevice{scopeErrs: map[ErrorKind]*ReplayError{}}
	q := &fakeQueue{}
	g := New(dev, q)

	cases := []struct {
		name string
		ops  []Arg
		want string
	}{
		{"unknown op", []Arg{ListArg(StrArg("bogus"))}, "can't be replayed"},
		{"empty op", []Arg{ListArg()}, "starts with its name"},
		{"missing handle", []Arg{ListArg(StrArg("writeBuffer"), NumArg(99), NumArg(0), NumArg(0), NumArg(0))}, "no handle 99"},
		{"bad context", []Arg{ListArg(StrArg("context"), NumArg(1))}, "context op"},
		{"bad texture fmt", []Arg{ListArg(StrArg("texture"), NumArg(1), NumArg(4), NumArg(4), NumArg(1), StrArg(""))}, "format"},
		{"bad pass cmd", []Arg{
			ListArg(StrArg("texture"), NumArg(2), NumArg(4), NumArg(4), NumArg(1), StrArg("rgba8unorm"), NumArg(1), NumArg(1), NumArg(1)),
			ListArg(StrArg("view"), NumArg(3), NumArg(2), MapArg(map[string]Arg{})),
			ListArg(StrArg("pass"), MapArg(map[string]Arg{
				"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(3), "loadOp": StrArg("load")})),
			})),
			ListArg(StrArg("bogusCmd")),
			ListArg(StrArg("end")),
		}, "inside a render pass"},
	}
	for _, tc := range cases {
		err := g.Replay(tc.ops, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want error containing %q, got %v", tc.name, tc.want, err)
		}
	}

	dev.scopeErrs[ErrorValidation] = &ReplayError{Kind: ErrorValidation, Message: "validation boom"}
	if err := g.Replay([]Arg{ListArg(StrArg("buffer"), NumArg(50), NumArg(16), NumArg(1))}, nil); err == nil || !strings.Contains(err.Error(), "validation boom") {
		t.Fatalf("expected scope error, got %v", err)
	}
}

func TestReplayPassSkippingTypeChecksAndEdgeErrors(t *testing.T) {
	// Build a base set of resources to exercise type mismatches, pass skipping, and draw/buffer errors.
	dev := &fakeDevice{scopeErrs: map[ErrorKind]*ReplayError{}}
	q := &fakeQueue{}
	g := New(dev, q)

	setupOps := []Arg{
		ListArg(StrArg("context"), NumArg(1), StrArg("zero"), StrArg("bgra8unorm"), StrArg("opaque")),
		ListArg(StrArg("view"), NumArg(2), NumArg(1), MapArg(map[string]Arg{})),
		ListArg(StrArg("buffer"), NumArg(3), NumArg(512), NumArg(1)),
		ListArg(StrArg("texture"), NumArg(4), NumArg(4), NumArg(4), NumArg(1), StrArg("rgba8unorm"), NumArg(1), NumArg(1), NumArg(1)),
		ListArg(StrArg("view"), NumArg(5), NumArg(4), MapArg(map[string]Arg{})),
		ListArg(StrArg("bindGroupLayout"), NumArg(6), MapArg(map[string]Arg{})),
		ListArg(StrArg("bindGroup"), NumArg(7), MapArg(map[string]Arg{
			"layout":  NumArg(6),
			"entries": ListArg(),
		})),
	}
	if err := g.Replay(setupOps, nil); err != nil {
		t.Fatalf("setup Replay failed: %v", err)
	}

	// Undrawable 0x0 canvas skips render pass commands cleanly both with and without "end".
	skipWithEnd := []Arg{
		ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(2)})),
		})),
		ListArg(StrArg("draw"), NumArg(3), NumArg(1), NumArg(0), NumArg(0)),
		ListArg(StrArg("end")),
	}
	if err := g.Replay(skipWithEnd, nil); err != nil {
		t.Fatalf("undrawable pass with end failed: %v", err)
	}
	skipEOF := []Arg{
		ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(2)})),
		})),
		ListArg(StrArg("draw"), NumArg(3), NumArg(1), NumArg(0), NumArg(0)),
	}
	if err := g.Replay(skipEOF, nil); err != nil {
		t.Fatalf("undrawable pass without end failed: %v", err)
	}

	// Drawable pass reaching EOF without "end" finishes cleanly and drops encoder.
	passEOF := []Arg{
		ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(5)})),
		})),
		ListArg(StrArg("setVertexBuffer"), NumArg(0), NumArg(3), NumArg(0), NumArg(0)),
	}
	if err := g.Replay(passEOF, nil); err != nil {
		t.Fatalf("drawable pass without end failed: %v", err)
	}

	// Exercise resource kind mismatches, canvas-only texture rule, bindGroup/pass validation errors.
	passErr := func(cmd Arg) []Arg {
		return []Arg{
			ListArg(StrArg("pass"), MapArg(map[string]Arg{
				"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(5)})),
			})),
			cmd,
			ListArg(StrArg("end")),
		}
	}
	errCases := []struct {
		name string
		ops  []Arg
		want string
	}{
		{"canvas as copy texture", []Arg{ListArg(StrArg("writeTexture"), NumArg(1), NumArg(0), ListArg(NumArg(0), NumArg(0), NumArg(0)), NumArg(0), NumArg(0), NumArg(16), NumArg(1), ListArg(NumArg(1), NumArg(1), NumArg(1)))}, "render pass attachment"},
		{"wrong kind buffer", []Arg{ListArg(StrArg("writeBuffer"), NumArg(4), NumArg(0), NumArg(0), NumArg(0))}, "not a buffer"},
		{"wrong kind texture", []Arg{ListArg(StrArg("view"), NumArg(20), NumArg(3), MapArg(map[string]Arg{}))}, "not a texture"},
		{"slice out of range", []Arg{ListArg(StrArg("writeBuffer"), NumArg(3), NumArg(0), NumArg(0), NumArg(10))}, "outside the batch"},
		{"bad loadOp", []Arg{ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(5), "loadOp": StrArg("nope")})),
		}))}, "nope"},
		{"bad storeOp", []Arg{ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(5), "storeOp": StrArg("nope")})),
		}))}, "nope"},
		{"bad clearValue", []Arg{ListArg(StrArg("pass"), MapArg(map[string]Arg{
			"colorAttachments": ListArg(MapArg(map[string]Arg{"view": NumArg(5), "loadOp": StrArg("clear"), "clearValue": StrArg("bad")})),
		}))}, "clearValue"},
		{"bindGroup canvas view", []Arg{ListArg(StrArg("bindGroup"), NumArg(21), MapArg(map[string]Arg{
			"layout": NumArg(6),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding":  NumArg(0),
				"resource": MapArg(map[string]Arg{"view": NumArg(2)}),
			})),
		}))}, "render pass attachment"},
		{"bindGroup unaligned buffer", []Arg{ListArg(StrArg("bindGroup"), NumArg(22), MapArg(map[string]Arg{
			"layout": NumArg(6),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding":  NumArg(0),
				"resource": MapArg(map[string]Arg{"buffer": NumArg(3), "offset": NumArg(16), "size": NumArg(16)}),
			})),
		}))}, "multiple of 256"},
		{"bindGroup zero size buffer", []Arg{ListArg(StrArg("bindGroup"), NumArg(23), MapArg(map[string]Arg{
			"layout": NumArg(6),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding":  NumArg(0),
				"resource": MapArg(map[string]Arg{"buffer": NumArg(3), "offset": NumArg(0), "size": NumArg(0)}),
			})),
		}))}, "must be over 0"},
		{"bindGroup wrong sampler", []Arg{ListArg(StrArg("bindGroup"), NumArg(24), MapArg(map[string]Arg{
			"layout": NumArg(6),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding":  NumArg(0),
				"resource": MapArg(map[string]Arg{"sampler": NumArg(3)}),
			})),
		}))}, "not a sampler"},
		{"bindGroup wrong view", []Arg{ListArg(StrArg("bindGroup"), NumArg(25), MapArg(map[string]Arg{
			"layout": NumArg(6),
			"entries": ListArg(MapArg(map[string]Arg{
				"binding":  NumArg(0),
				"resource": MapArg(map[string]Arg{"view": NumArg(3)}),
			})),
		}))}, "not a view"},
		{"setBindGroup bad offset", passErr(ListArg(StrArg("setBindGroup"), NumArg(0), NumArg(7), ListArg(NumArg(12)))), "multiple of 256"},
		{"setBindGroup wrong kind", passErr(ListArg(StrArg("setBindGroup"), NumArg(0), NumArg(3), ListArg())), "not a bind group"},
		{"setIndexBuffer bad fmt", passErr(ListArg(StrArg("setIndexBuffer"), NumArg(3), StrArg("uint8"), NumArg(0), NumArg(16))), "index format"},
		{"setVertexBuffer oob", passErr(ListArg(StrArg("setVertexBuffer"), NumArg(0), NumArg(3), NumArg(400), NumArg(200))), "outside the buffer"},
		{"draw overflow", passErr(ListArg(StrArg("draw"), NumArg(math.MaxUint32), NumArg(1), NumArg(1), NumArg(0))), "past 2^32"},
		{"drawIndexed bad baseVertex", passErr(ListArg(StrArg("drawIndexed"), NumArg(3), NumArg(1), NumArg(0), StrArg("bad"), NumArg(0))), "baseVertex"},
	}
	for _, tc := range errCases {
		err := g.Replay(tc.ops, nil)
		if err == nil {
			t.Errorf("%s: expected error", tc.name)
		} else if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.want, err)
		}
	}
}
