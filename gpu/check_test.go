package gpu

import (
	"strings"
	"testing"
)

func mustOps(t *testing.T, jsonOps string) []Arg {
	// Parse a JSON array of GPU ops for Checks tests.
	t.Helper()
	a := mustJSON(t, jsonOps)
	list, ok := a.List()
	if !ok {
		t.Fatalf("expected op list")
	}
	return list
}

func TestChecksFullLifecycleAndOps(t *testing.T) {
	// Run a valid batch exercising every major resource creation, copy, and render pass op.
	c := NewChecks()
	hasCanvas := func(k string) bool { return k == "main" }

	setupOps := mustOps(t, `[
		["context", 1, "main", "rgba8unorm", "premultiplied"],
		["buffer", 2, 256, 12],
		["buffer", 3, 256, 48],
		["texture", 4, 64, 64, 1, "rgba8unorm", 23, 1, 1],
		["texture", 5, 64, 64, 1, "depth24plus", 16, 1, 1],
		["view", 6, 4, {"dimension":"2d","baseMipLevel":0,"mipLevelCount":1,"baseArrayLayer":0,"arrayLayerCount":1}],
		["view", 7, 5, {"dimension":"2d","baseMipLevel":0,"mipLevelCount":1,"baseArrayLayer":0,"arrayLayerCount":1}],
		["view", 8, 1, {"dimension":"2d","baseMipLevel":0,"mipLevelCount":1,"baseArrayLayer":0,"arrayLayerCount":1}],
		["sampler", 9, {"addressModeU":"repeat","addressModeV":"clamp-to-edge","addressModeW":"mirror-repeat","magFilter":"linear","minFilter":"nearest","mipmapFilter":"linear","lodMinClamp":0,"lodMaxClamp":4,"compare":"less","maxAnisotropy":4}],
		["shader", 10, "@vertex fn vs() -> @builtin(position) vec4f { return vec4f(0.0); }"],
		["bindGroupLayout", 11, {"entries":[
			{"binding":0,"visibility":1,"buffer":{"type":"uniform","hasDynamicOffset":true,"minBindingSize":16},"sampler":null,"texture":null},
			{"binding":1,"visibility":2,"buffer":null,"sampler":{"type":"filtering"},"texture":null},
			{"binding":2,"visibility":2,"buffer":null,"sampler":null,"texture":{"sampleType":"float","viewDimension":"2d","multisampled":false}}
		]}],
		["pipelineLayout", 12, [11]],
		["renderPipeline", 13, {
			"layout":12,
			"vertex":{"module":10,"entryPoint":"vs","buffers":[{"arrayStride":16,"stepMode":"vertex","attributes":[{"format":"float32x4","offset":0,"shaderLocation":0}]}]},
			"fragment":{"module":10,"entryPoint":"fs","targets":[{"format":"rgba8unorm","writeMask":15,"blend":{"color":{"srcFactor":"src-alpha","dstFactor":"one-minus-src-alpha","operation":"add"},"alpha":{"srcFactor":"one","dstFactor":"zero","operation":"add"}}}]},
			"primitive":{"topology":"triangle-list","frontFace":"ccw","cullMode":"back","stripIndexFormat":null,"unclippedDepth":false},
			"depthStencil":{"format":"depth24plus","depthWriteEnabled":true,"depthCompare":"less","depthBias":0,"depthBiasSlopeScale":0,"depthBiasClamp":0},
			"multisample":{"count":1,"mask":1,"alphaToCoverageEnabled":false}
		}],
		["autoLayout", 14, 13, 0],
		["bindGroup", 15, {"layout":11,"entries":[
			{"binding":0,"resource":{"buffer":2,"offset":0,"size":64}},
			{"binding":1,"resource":{"sampler":9}},
			{"binding":2,"resource":{"view":6}}
		]}],
		["writeBuffer", 2, 0, 0, 16],
		["writeTexture", 4, 0, [0,0,0], 0, 256, 256, 64, [64,64,1]],
		["copyBufferToBuffer", 2, 0, 3, 0, 16],
		["copyBufferToTexture", 2, 0, 256, 64, 4, 0, [0,0,0], [64,64,1]],
		["copyTextureToTexture", 4, 0, [0,0,0], 4, 0, [0,0,0], [64,64,1]],
		["pass", {"colorAttachments":[{"view":8,"resolveTarget":null,"loadOp":"clear","storeOp":"store","clearValue":[0,0,0,1]}],"depthStencilAttachment":{"view":7,"depthLoadOp":"clear","depthStoreOp":"store","depthClearValue":1,"depthReadOnly":false}}],
		["setPipeline", 13],
		["setBindGroup", 0, 15, [0]],
		["setVertexBuffer", 0, 3, 0, 64],
		["setIndexBuffer", 3, "uint16", 0, 32],
		["setViewport", 0, 0, 64, 64, 0, 1],
		["setScissorRect", 0, 0, 64, 64],
		["draw", 3, 1, 0, 0],
		["drawIndexed", 3, 1, 0, 0, 0],
		["end"],
		["submit"],
		["destroy", 4],
		["destroy", 2]
	]`)

	if fail := c.Batch(setupOps, 256, hasCanvas); fail != nil {
		t.Fatalf("expected valid batch, got failure: %v", fail)
	}
	if c.Last() != 15 {
		t.Fatalf("Last() = %v, want 15", c.Last())
	}

	// Verify Rendered detects the canvas key targeted by the render pass.
	rendered := c.Rendered(setupOps)
	if len(rendered) != 1 || rendered[0] != "main" {
		t.Fatalf("Rendered = %v, want [main]", rendered)
	}

	// Verify EndFrame, Made, and Lost state transitions.
	c.EndFrame()
	c.Made(20)
	if c.Last() != 20 {
		t.Fatalf("Last() after Made(20) = %v", c.Last())
	}
	c.Lost()
	if c.Last() != 20 {
		t.Fatalf("Last() after Lost() = %v", c.Last())
	}
}

func TestChecksValidationErrors(t *testing.T) {
	// Exercise key error paths: unknown op, arity, pass state, missing handle, limits, and error op.
	hasCanvas := func(k string) bool { return k == "main" }
	ctxAndView := `["context", 1, "main", "rgba8unorm", "opaque"],["view", 2, 1, {"dimension":"2d","baseMipLevel":0,"mipLevelCount":1,"baseArrayLayer":0,"arrayLayerCount":1}]`
	passOp := `["pass",{"colorAttachments":[{"view":2,"resolveTarget":null,"clearValue":[0,0,0,1],"loadOp":"clear","storeOp":"store"}],"depthStencilAttachment":null}]`

	cases := []struct {
		name  string
		ops   string
		bytes int
		want  string
	}{
		{"unknown op", `[["bogusOp"]]`, 0, "unknown op"},
		{"bad arity", `[["submit", 1]]`, 0, "takes 0 arguments"},
		{"error op", `[["error", "program failed"]]`, 0, "program failed"},
		{"draw outside pass", `[["draw", 3, 1, 0, 0]]`, 0, "outside a render pass"},
		{"unclosed pass", "[" + ctxAndView + "," + passOp + "]", 0, "still open"},
		{"nested pass", "[" + ctxAndView + "," + passOp + "," + passOp + "]", 0, "inside a render pass"},
		{"unknown canvas", `[["context", 1, "nope", "rgba8unorm", "opaque"]]`, 0, "no GPU canvas"},
		{"bad buffer limit", `[["buffer", 1, 999999999, 4]]`, 0, "over the limit"},
		{"bad buffer flags", `[["buffer", 1, 16, 9999]]`, 0, "must combine"},
		{"missing handle", `[["writeBuffer", 99, 0, 0, 4]]`, 4, "no handle 99"},
		{"byte range oob", `[["buffer", 1, 16, 8],["writeBuffer", 1, 0, 4, 8]]`, 8, "bytes"},
		{"bad handle order", `[["buffer", 5, 16, 8],["buffer", 5, 16, 8]]`, 0, "handle"},
		{"bad shader size", `[["shader", 1, 123]]`, 0, "string"},
		{"bad texture format", `[["texture", 1, 4, 4, 1, "bogus", 4, 1, 1]]`, 0, "must be one of"},
		{"bad samples", `[["texture", 1, 4, 4, 1, "rgba8unorm", 16, 1, 2]]`, 0, "must be one of 1, 4"},
		{"bad bind group layout", `[["bindGroupLayout", 1, {"entries":[{"binding":0,"visibility":1}]}]]`, 0, "needs exactly one of buffer, sampler and texture"},
		{"bad color attachment empty", `[["pass", {"colorAttachments":[]}]]`, 0, "depthStencilAttachment"},
		{"bad pipeline auto", `[["shader", 1, ""],["renderPipeline", 2, {"layout":"bad","vertex":{"module":1}}]]`, 0, "layout"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Verify each invalid batch fails with the expected diagnostic substring.
			c := NewChecks()
			fail := c.Batch(mustOps(t, tc.ops), tc.bytes, hasCanvas)
			if fail == nil {
				t.Fatalf("expected failure containing %q, got nil", tc.want)
			}
			if !strings.Contains(fail.Error(), tc.want) {
				t.Fatalf("got error %q, want substring %q", fail.Error(), tc.want)
			}
		})
	}

	// Verify byte payload limit check.
	c := NewChecks()
	if fail := c.Batch(nil, MaxBytes+1, hasCanvas); fail == nil {
		t.Fatal("expected MaxBytes failure")
	}
}
