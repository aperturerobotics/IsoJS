package gpu

import (
	"strings"
	"testing"
)

func mustJSON(t *testing.T, s string) Arg {
	// Parse JSON fixture or fail the test immediately.
	t.Helper()
	a, err := FromJSON([]byte(s))
	if err != nil {
		t.Fatalf("FromJSON(%s) failed: %v", s, err)
	}
	return a
}

func mustObj(t *testing.T, s string) Obj {
	// Parse JSON fixture as a descriptor Obj or fail the test.
	t.Helper()
	a := mustJSON(t, s)
	o, err := Of(&a, "desc")
	if err != nil {
		t.Fatalf("Of(%s) failed: %v", s, err)
	}
	return o
}

func TestArgFromJSONAndAccessors(t *testing.T) {
	// Parse nested JSON with all supported kinds.
	root := mustJSON(t, `{"n":null,"b":true,"num":42.5,"s":"rgba8unorm","arr":[1,"x"],"obj":{"k":2}}`)
	if root.Kind != ArgMap {
		t.Fatalf("expected ArgMap, got %v", root.Kind)
	}
	if !root.Has("b") || root.Has("missing") {
		t.Fatal("Has mismatch")
	}
	if (Arg{Kind: ArgNum}).Has("b") {
		t.Fatal("non-map Has must be false")
	}
	if _, ok := (Arg{Kind: ArgNum}).Get("b"); ok {
		t.Fatal("non-map Get must fail")
	}
	if v, ok := root.Get("b"); !ok {
		t.Fatal("Get(b) failed")
	} else if b, ok := v.Bool(); !ok || !b {
		t.Fatalf("Bool = (%v, %v)", b, ok)
	}
	if _, ok := root.Bool(); ok {
		t.Fatal("map Bool must fail")
	}
	if v, _ := root.Get("num"); true {
		if n, ok := v.F64(); !ok || n != 42.5 {
			t.Fatalf("F64 = (%v, %v)", n, ok)
		}
	}
	if _, ok := root.F64(); ok {
		t.Fatal("map F64 must fail")
	}

	// Verify list, enum, and invalid JSON handling.
	if v, _ := root.Get("arr"); true {
		if list, ok := v.List(); !ok || len(list) != 2 {
			t.Fatalf("List = (%v, %v)", list, ok)
		}
	}
	if _, ok := root.List(); ok {
		t.Fatal("map List must fail")
	}
	if v, _ := root.Get("s"); true {
		if s, ok := v.Enumeration("bgra8unorm", "rgba8unorm"); !ok || s != "rgba8unorm" {
			t.Fatalf("Enumeration match failed: (%q, %v)", s, ok)
		}
		if _, ok := v.Enumeration("bgra8unorm"); ok {
			t.Fatal("Enumeration should reject unlisted value")
		}
	}
	if _, ok := root.Enumeration("a"); ok {
		t.Fatal("non-string Enumeration must fail")
	}
	if _, err := FromJSON([]byte("{bad")); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestDescPrimitivesAndObj(t *testing.T) {
	// Verify Fail formatting for both messages and missing handles.
	if got := MissingHandle(7).Error(); got != "missing handle 7" {
		t.Fatalf("MissingHandle.Error = %q", got)
	}
	if got := failMsg("bad").Error(); got != "bad" {
		t.Fatalf("failMsg.Error = %q", got)
	}

	// Verify Int, U32Of, U64Of, Num, Handle, ListOf, Triple.
	n5 := Arg{Kind: ArgNum, N: 5}
	nNeg := Arg{Kind: ArgNum, N: -1}
	nFrac := Arg{Kind: ArgNum, N: 1.5}
	nZero := Arg{Kind: ArgNum, N: 0}
	if v, err := U32Of(&n5, "x"); err != nil || v != 5 {
		t.Fatalf("U32Of = (%d, %v)", v, err)
	}
	if _, err := U32Of(&nNeg, "x"); err == nil {
		t.Fatal("expected error for negative U32")
	}
	if _, err := U64Of(&nFrac, "x"); err == nil {
		t.Fatal("expected error for fractional U64")
	}
	if v, err := Num(&nFrac, "x"); err != nil || v != 1.5 {
		t.Fatalf("Num = (%v, %v)", v, err)
	}
	if _, err := Num(nil, "x"); err == nil {
		t.Fatal("expected error for nil Num")
	}
	if h, err := Handle(&n5, "h"); err != nil || h != 5 {
		t.Fatalf("Handle = (%d, %v)", h, err)
	}
	if _, err := Handle(&nZero, "h"); err == nil {
		t.Fatal("expected error for zero Handle")
	}
	if list, err := ListOf(nil, "l"); err != nil || list != nil {
		t.Fatalf("ListOf(nil) = (%v, %v)", list, err)
	}
	if _, err := ListOf(&n5, "l"); err == nil {
		t.Fatal("expected error for non-list")
	}
	t2 := mustJSON(t, `[10, 20]`)
	if got, err := Triple(&t2, "size", 1); err != nil || got != [3]uint32{10, 20, 1} {
		t.Fatalf("Triple = (%v, %v)", got, err)
	}
	t4 := mustJSON(t, `[1, 2, 3, 4]`)
	if _, err := Triple(&t4, "size", 1); err == nil {
		t.Fatal("expected error for >3 items in Triple")
	}
	tBad := mustJSON(t, `[1, -1]`)
	if _, err := Triple(&tBad, "size", 1); err == nil {
		t.Fatal("expected error for invalid element in Triple")
	}

	// Verify Obj methods and null-as-absent semantics.
	if _, err := Of(&n5, "o"); err == nil {
		t.Fatal("expected error for non-object")
	}
	if o, err := Of(nil, "o"); err != nil || o.Has("k") {
		t.Fatalf("Of(nil) = (%+v, %v)", o, err)
	}
	o := mustObj(t, `{"u":7,"n":null,"f":2.5,"b":true,"s":"hi","sub":{"x":1},"arr":[1]}`)
	if o.Has("n") || !o.Has("u") {
		t.Fatal("null field must be treated as absent")
	}
	if v, err := o.U32("u", 0); err != nil || v != 7 {
		t.Fatalf("U32 = (%d, %v)", v, err)
	}
	if v, err := o.U32("missing", 9); err != nil || v != 9 {
		t.Fatalf("U32 default = (%d, %v)", v, err)
	}
	if v, err := o.U64("u", 0); err != nil || v != 7 {
		t.Fatalf("U64 = (%d, %v)", v, err)
	}
	if p, err := o.OptU32("u"); err != nil || p == nil || *p != 7 {
		t.Fatalf("OptU32 = (%v, %v)", p, err)
	}
	if p, err := o.OptU32("missing"); err != nil || p != nil {
		t.Fatalf("OptU32 missing = (%v, %v)", p, err)
	}
	if _, err := o.OptU32("s"); err == nil {
		t.Fatal("expected OptU32 error on string")
	}
	if v, err := o.F64("f", 0); err != nil || v != 2.5 {
		t.Fatalf("F64 = (%v, %v)", v, err)
	}
	if v, err := o.Bool("b", false); err != nil || !v {
		t.Fatalf("Bool = (%v, %v)", v, err)
	}
	if _, err := o.Bool("s", false); err == nil {
		t.Fatal("expected Bool error on string")
	}
	if sub, err := o.ObjField("sub"); err != nil || sub == nil || !sub.Has("x") {
		t.Fatalf("ObjField = (%v, %v)", sub, err)
	}
	if _, err := o.ObjField("s"); err == nil {
		t.Fatal("expected ObjField error on string")
	}
	if list, err := o.List("arr"); err != nil || len(list) != 1 {
		t.Fatalf("List = (%v, %v)", list, err)
	}
	if s, ok, err := o.Str("s"); err != nil || !ok || s != "hi" {
		t.Fatalf("Str = (%q, %v, %v)", s, ok, err)
	}
	if _, ok, err := o.Str("missing"); err != nil || ok {
		t.Fatalf("Str missing = (%v, %v)", ok, err)
	}
	if _, _, err := o.Str("u"); err == nil {
		t.Fatal("expected Str error on number")
	}
	if _, _, err := OptEnum(o, "u", ParseTextureFormat); err == nil {
		t.Fatal("expected OptEnum error on non-string")
	}
	if _, _, err := OptEnum(o, "s", ParseTextureFormat); err == nil || !strings.Contains(err.Error(), "not in the subset") {
		t.Fatalf("expected subset error, got %v", err)
	}
	if c, ok := ParseLoadOp("clear"); !ok || !c {
		t.Fatal("ParseLoadOp(clear) failed")
	}
	if c, ok := ParseLoadOp("load"); !ok || c {
		t.Fatal("ParseLoadOp(load) failed")
	}
	if _, ok := ParseLoadOp("bad"); ok {
		t.Fatal("ParseLoadOp(bad) should fail")
	}
	if s, ok := ParseStoreOp("discard"); !ok || s != "discard" {
		t.Fatal("ParseStoreOp failed")
	}
}

func TestDescParsers(t *testing.T) {
	// ParseView valid & invalid.
	view, err := ParseView(mustObj(t, `{"format":"rgba8unorm","dimension":"2d-array","aspect":"depth-only","baseMipLevel":1,"mipLevelCount":2,"baseArrayLayer":3,"arrayLayerCount":4}`))
	if err != nil || !view.HasFormat || view.Format != "rgba8unorm" || !view.HasDimension || view.Dimension != "2d-array" || view.Aspect != "depth-only" || *view.MipLevelCount != 2 || *view.ArrayLayerCount != 4 {
		t.Fatalf("ParseView = (%+v, %v)", view, err)
	}
	if _, err := ParseView(mustObj(t, `{"format":"invalid"}`)); err == nil {
		t.Fatal("expected ParseView format error")
	}

	// ParseSampler valid (including anisotropy clamping) & invalid.
	samp, err := ParseSampler(mustObj(t, `{"addressModeU":"repeat","addressModeV":"mirror-repeat","addressModeW":"clamp-to-edge","magFilter":"linear","minFilter":"linear","mipmapFilter":"linear","lodMinClamp":1,"lodMaxClamp":8,"compare":"less","maxAnisotropy":70000}`))
	if err != nil || !samp.HasCompare || samp.Compare != "less" || samp.AnisotropyClamp != 65535 || samp.LodMaxClamp != 8 {
		t.Fatalf("ParseSampler = (%+v, %v)", samp, err)
	}
	if _, err := ParseSampler(mustObj(t, `{"compare":"nope"}`)); err == nil {
		t.Fatal("expected ParseSampler compare error")
	}

	// ParseLayoutEntry: buffer, sampler, texture, and error cases.
	bufEntry, err := ParseLayoutEntry(mustObj(t, `{"binding":1,"visibility":3,"buffer":{"type":"read-only-storage","hasDynamicOffset":true,"minBindingSize":64}}`))
	if err != nil || bufEntry.Kind != "buffer" || bufEntry.BufferType != "read-only-storage" || !bufEntry.HasDynamicOffset || bufEntry.MinBindingSize != 64 || bufEntry.Binding != 1 {
		t.Fatalf("ParseLayoutEntry buffer = (%+v, %v)", bufEntry, err)
	}
	sampEntry, err := ParseLayoutEntry(mustObj(t, `{"binding":2,"visibility":2,"sampler":{"type":"comparison"}}`))
	if err != nil || sampEntry.Kind != "sampler" || sampEntry.SamplerType != "comparison" {
		t.Fatalf("ParseLayoutEntry sampler = (%+v, %v)", sampEntry, err)
	}
	texEntry, err := ParseLayoutEntry(mustObj(t, `{"binding":3,"visibility":2,"texture":{"sampleType":"depth","viewDimension":"cube","multisampled":true}}`))
	if err != nil || texEntry.Kind != "texture" || texEntry.SampleType != "depth" || texEntry.ViewDimension != "cube" || !texEntry.Multisampled {
		t.Fatalf("ParseLayoutEntry texture = (%+v, %v)", texEntry, err)
	}
	if _, err := ParseLayoutEntry(mustObj(t, `{"visibility":99,"buffer":{}}`)); err == nil {
		t.Fatal("expected visibility error")
	}
	if _, err := ParseLayoutEntry(mustObj(t, `{"visibility":1}`)); err == nil {
		t.Fatal("expected missing resource error")
	}

	// ParseVertexBuffer valid & invalid.
	vb, err := ParseVertexBuffer(mustObj(t, `{"arrayStride":16,"stepMode":"instance","attributes":[{"format":"float32x4","offset":0,"shaderLocation":0}]}`))
	if err != nil || vb.ArrayStride != 16 || vb.StepMode != "instance" || len(vb.Attributes) != 1 || vb.Attributes[0].Format != "float32x4" {
		t.Fatalf("ParseVertexBuffer = (%+v, %v)", vb, err)
	}
	if _, err := ParseVertexBuffer(mustObj(t, `{"attributes":[{"format":"bad"}]}`)); err == nil {
		t.Fatal("expected vertex attribute format error")
	}

	// ParsePrimitive valid & unclippedDepth rejection.
	prim, err := ParsePrimitive(mustObj(t, `{"topology":"triangle-strip","stripIndexFormat":"uint16","frontFace":"cw","cullMode":"back"}`))
	if err != nil || prim.Topology != "triangle-strip" || !prim.HasStripFormat || prim.StripIndexFormat != "uint16" || prim.FrontFace != "cw" || !prim.HasCullMode || prim.CullMode != "back" {
		t.Fatalf("ParsePrimitive = (%+v, %v)", prim, err)
	}
	if _, err := ParsePrimitive(mustObj(t, `{"unclippedDepth":true}`)); err == nil {
		t.Fatal("expected unclippedDepth error")
	}

	// ParseDepthStencil valid & invalid depthBias.
	ds, err := ParseDepthStencil(mustObj(t, `{"format":"depth32float","depthWriteEnabled":true,"depthCompare":"less-equal","depthBias":-2,"depthBiasSlopeScale":1.5,"depthBiasClamp":0.5}`))
	if err != nil || ds.Format != "depth32float" || ds.DepthWriteEnabled == nil || !*ds.DepthWriteEnabled || !ds.HasDepthCompare || ds.DepthBias != -2 {
		t.Fatalf("ParseDepthStencil = (%+v, %v)", ds, err)
	}
	if _, err := ParseDepthStencil(mustObj(t, `{"depthBias":1.5}`)); err == nil {
		t.Fatal("expected depthBias integer error")
	}

	// ParseColorTarget with blend & invalid writeMask.
	ct, err := ParseColorTarget(mustObj(t, `{"format":"bgra8unorm","writeMask":15,"blend":{"color":{"srcFactor":"src-alpha","dstFactor":"one-minus-src-alpha","operation":"add"},"alpha":{"srcFactor":"one","dstFactor":"zero","operation":"max"}}}`))
	if err != nil || ct.Format != "bgra8unorm" || ct.Blend == nil || ct.Blend.Color.SrcFactor != "src-alpha" || ct.Blend.Alpha.Operation != "max" {
		t.Fatalf("ParseColorTarget = (%+v, %v)", ct, err)
	}
	if _, err := ParseColorTarget(mustObj(t, `{"writeMask":16}`)); err == nil {
		t.Fatal("expected writeMask error")
	}

	// ParseMultisample.
	ms, err := ParseMultisample(mustObj(t, `{"count":4,"mask":15,"alphaToCoverageEnabled":true}`))
	if err != nil || ms.Count != 4 || ms.Mask != 15 || !ms.AlphaToCoverageEnabled {
		t.Fatalf("ParseMultisample = (%+v, %v)", ms, err)
	}

	// ParseColor: nil, list, map, and invalid.
	if c, err := ParseColor(nil); err != nil || c != (Color{}) {
		t.Fatalf("ParseColor(nil) = (%+v, %v)", c, err)
	}
	listColor := mustJSON(t, `[0.1, 0.2, 0.3, 1.0]`)
	if c, err := ParseColor(&listColor); err != nil || c != (Color{0.1, 0.2, 0.3, 1.0}) {
		t.Fatalf("ParseColor(list) = (%+v, %v)", c, err)
	}
	mapColor := mustJSON(t, `{"r":0.5,"g":0.6,"b":0.7,"a":0.8}`)
	if c, err := ParseColor(&mapColor); err != nil || c != (Color{0.5, 0.6, 0.7, 0.8}) {
		t.Fatalf("ParseColor(map) = (%+v, %v)", c, err)
	}
	badColor := mustJSON(t, `[1, 2]`)
	if _, err := ParseColor(&badColor); err == nil {
		t.Fatal("expected error for 2-element color")
	}
}
