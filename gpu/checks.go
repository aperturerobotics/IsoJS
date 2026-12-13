package gpu

import (
	"fmt"
	"math"
	"strings"
)

// Checks validates GPU op batches against host limits, handle lifetimes, and argument shapes.
type Checks struct {
	handles map[uint64]*handleEntry
	last    float64
	live    int
	// Resources is the bytes the live buffers and textures take together.
	Resources float64
	passes    uint32
	draws     uint32
	stale     float64
}

// NewChecks returns an initialized Checks state.
func NewChecks() *Checks {
	return &Checks{
		handles: make(map[uint64]*handleEntry),
	}
}

// Last returns the greatest handle number created so far.
func (c *Checks) Last() float64 {
	return c.last
}

// Made records that handles up to last were created prior to snapshot restore.
func (c *Checks) Made(last float64) {
	if last > c.last {
		c.last = last
	}
}

// Lost clears all live handles after a device loss while preserving the high-water handle counter.
func (c *Checks) Lost() {
	// Reset live tracking while marking previous handles as stale.
	clear(c.handles)
	c.live = 0
	c.Resources = 0
	c.stale = c.last
}

// EndFrame resets per-frame pass and draw counters.
func (c *Checks) EndFrame() {
	c.passes = 0
	c.draws = 0
}

func (c *Checks) ensureInit() {
	if c.handles == nil {
		c.handles = make(map[uint64]*handleEntry)
	}
}

func (c *Checks) find(v *Arg, p valPath, kinds ...handleKind) (*handleEntry, error) {
	// Look up the handle and verify its kind and liveness.
	h, err := checkWhole(v, p)
	if err != nil {
		return nil, err
	}
	found, ok := c.handles[uint64(h)]
	if !ok {
		return nil, &invalidErr{missing: h, isMiss: true}
	}

	// Verify the handle kind matches one of the allowed kinds.
	matched := false
	for _, k := range kinds {
		if found.kind == k {
			matched = true
			break
		}
	}
	if !matched {
		names := make([]string, len(kinds))
		for i, k := range kinds {
			names[i] = k.String()
		}
		return nil, checkFail(fmt.Sprintf("handle %s is a %s, not a %s", fmtNum(h), found.kind, strings.Join(names, " or ")))
	}
	if found.destroyed {
		return nil, checkFail(fmt.Sprintf("handle %s was destroyed", fmtNum(h)))
	}
	return found, nil
}

func (c *Checks) notCanvas(h float64, p valPath) error {
	if found, ok := c.handles[uint64(h)]; ok && found.kind == kindContext && found.hasKey {
		return checkFail(fmt.Sprintf("%s uses canvas %q's texture, which can only be rendered into", p, found.key))
	}
	return nil
}

func (c *Checks) copied(v *Arg, p valPath) error {
	// Check the handle is a number and not a canvas's texture, then that it is a
	// live texture.
	h, err := checkWhole(v, p)
	if err != nil {
		return err
	}
	if err := c.notCanvas(h, p); err != nil {
		return err
	}
	_, err = c.find(v, p, kindTexture)
	return err
}

func (c *Checks) create(v *Arg, p valPath, made *handleEntry) error {
	// Verify the handle number is a new, higher one.
	h, err := checkWhole(v, p)
	if err != nil {
		return err
	}
	if h <= c.last {
		return checkFail(fmt.Sprintf("handle %s was already used", fmtNum(h)))
	}

	// Record the handle and count it against the live handle limit.
	c.last = h
	c.handles[uint64(h)] = made
	c.live++
	if _, err := checkLimit(float64(c.live), float64(MaxHandles), textPath("the number of live handles")); err != nil {
		return err
	}

	// Count the resource's bytes against the memory limit.
	if made.bytes != 0 {
		c.Resources += made.bytes
		if _, err := checkLimit(c.Resources, MaxResources, textPath("the size of buffers and textures")); err != nil {
			return err
		}
	}
	return nil
}

func (c *Checks) free(h float64) {
	// Mark resource destroyed and cascade destruction to views referencing it.
	found, ok := c.handles[uint64(h)]
	if !ok {
		return
	}
	found.destroyed = true
	c.live--
	c.Resources -= found.bytes
	for _, other := range c.handles {
		if other.kind == kindView && other.texture == h && !other.destroyed {
			other.destroyed = true
			c.live--
		}
	}
}

// Rendered returns the canvas keys rendered into by ops, in order of first appearance.
func (c *Checks) Rendered(ops []Arg) []string {
	var keys []string
	return c.RenderedInto(ops, keys)
}

// RenderedInto appends the rendered canvas keys into keys[:0] and returns the resulting slice.
func (c *Checks) RenderedInto(ops []Arg, keys []string) []string {
	// Collect context and view definitions introduced in this batch.
	textures := make(map[uint64]float64)
	contexts := make(map[uint64]string)
	for i := range ops {
		if ops[i].Kind != ArgList || len(ops[i].L) < 3 {
			continue
		}
		o := ops[i].L
		if o[0].Kind != ArgStr || o[1].Kind != ArgNum {
			continue
		}
		hBits := math.Float64bits(o[1].N)
		if o[0].S == "context" && o[2].Kind == ArgStr {
			contexts[hBits] = o[2].S
		} else if o[0].S == "view" && o[2].Kind == ArgNum {
			textures[hBits] = o[2].N
		}
	}

	// Define the canvas key of a context handle, from this batch's contexts first
	// and then the live handles.
	resolveContext := func(h float64) (string, bool) {
		if key, ok := contexts[math.Float64bits(h)]; ok {
			return key, true
		}
		if math.Trunc(h) == h && h >= 0 {
			if f, ok := c.handles[uint64(h)]; ok && f.kind == kindContext && f.hasKey {
				return f.key, true
			}
		}
		return "", false
	}

	// Scan render passes for color attachments or resolve targets backed by canvas contexts.
	keys = keys[:0]
	for i := range ops {
		if ops[i].Kind != ArgList || len(ops[i].L) < 2 {
			continue
		}
		o := ops[i].L
		if o[0].Kind != ArgStr || o[0].S != "pass" || o[1].Kind != ArgMap {
			continue
		}
		att := rec{fields: o[1].M}.get("colorAttachments")
		if att == nil || att.Kind != ArgList {
			continue
		}
		for j := range att.L {
			if att.L[j].Kind != ArgMap {
				continue
			}
			aRec := rec{fields: att.L[j].M}
			for _, member := range [2]string{"view", "resolveTarget"} {
				vArg := aRec.get(member)
				if vArg == nil || vArg.Kind != ArgNum {
					continue
				}
				view := vArg.N
				tex, ok := textures[math.Float64bits(view)]
				if !ok && math.Trunc(view) == view && view >= 0 {
					if f, exists := c.handles[uint64(view)]; exists && f.kind == kindView {
						tex, ok = f.texture, true
					}
				}
				if !ok {
					continue
				}
				key, ok := resolveContext(tex)
				if !ok {
					continue
				}
				seen := false
				for _, k := range keys {
					if k == key {
						seen = true
						break
					}
				}
				if !seen {
					keys = append(keys, key)
				}
			}
		}
	}
	return keys
}

// Batch validates a complete batch of GPU ops and its byte payload.
func (c *Checks) Batch(ops []Arg, bytes int, canvas func(string) bool) *Failed {
	// Define how an error becomes a Failed, telling stale handles from missing
	// ones.
	c.ensureInit()
	stale := c.stale
	wrap := func(err error, at int) *Failed {
		// Mark a handle from before a device loss as stale, or say which handle is
		// missing, or give the message with the op index.
		inv := err.(*invalidErr)
		prefix := ""
		if at >= 0 {
			prefix = fmt.Sprintf("gpu op %d: ", at)
		}
		if inv.isMiss {
			if inv.missing >= 1 && inv.missing <= stale {
				return &Failed{Stale: true, OpIndex: at}
			}
			return &Failed{Message: fmt.Sprintf("%sno handle %s", prefix, fmtNum(inv.missing)), OpIndex: at}
		}
		return &Failed{Message: prefix + inv.msg, OpIndex: at}
	}

	// Enforce batch-level op count and byte size limits.
	if _, err := checkLimit(float64(len(ops)), float64(MaxOps), textPath("the number of ops in a batch")); err != nil {
		return wrap(err, -1)
	}
	if _, err := checkLimit(float64(bytes), float64(MaxBytes), textPath("the size of a batch's bytes")); err != nil {
		return wrap(err, -1)
	}

	// Validate each op in sequence and ensure no render pass remains open.
	open := false
	for i := range ops {
		if err := c.checkOp(&ops[i], &open, bytes, canvas); err != nil {
			return wrap(err, i)
		}
	}
	if open {
		return &Failed{
			Message: "a render pass is still open at the end of the batch",
			OpIndex: len(ops),
		}
	}
	return nil
}

func (c *Checks) checkOp(o *Arg, open *bool, bytes int, canvas func(string) bool) error {
	// Verify the op is a list with a known name and the arity that name takes.
	if o.Kind != ArgList || len(o.L) == 0 || o.L[0].Kind != ArgStr {
		return checkFail("an op is a list that starts with its name")
	}
	name := o.L[0].S
	arity, ok := opArity[name]
	if !ok {
		return checkFail(fmt.Sprintf("unknown op %q", name))
	}
	if len(o.L) != arity+1 {
		return checkFail(fmt.Sprintf("%q takes %d arguments", name, arity))
	}

	// Fail an error op with its message, and open a render pass at a pass op.
	if name == "error" {
		msg, err := checkText(&o.L[1], argPath(name, 1))
		if err != nil {
			return err
		}
		return checkFail(msg)
	}
	if name == "pass" {
		if *open {
			return checkFail("\"pass\" inside a render pass")
		}
		if err := c.checkPass(&o.L[1]); err != nil {
			return err
		}
		*open = true
		return nil
	}

	// Check the op is allowed inside or outside a render pass, then check its
	// arguments.
	inPass := inPassOps[name]
	if inPass && !*open {
		return checkFail(fmt.Sprintf("%q outside a render pass", name))
	}
	if !inPass && *open {
		return checkFail(fmt.Sprintf("%q inside a render pass", name))
	}
	if name == "end" {
		*open = false
		return nil
	}
	return c.checkArgs(name, o.L, bytes, canvas)
}

func (c *Checks) checkArgs(name string, o []Arg, bytes int, canvas func(string) bool) error {
	a := func(i int) valPath { return argPath(name, i) }
	at := func(i int) *Arg {
		if i < len(o) {
			return &o[i]
		}
		return nil
	}

	switch name {
	case "context":
		key, err := checkText(at(2), a(2))
		if err != nil {
			return err
		}
		if _, err := checkOneOf(at(3), []string{"bgra8unorm", "rgba8unorm"}, a(3)); err != nil {
			return err
		}
		if _, err := checkOneOf(at(4), []string{"opaque", "premultiplied"}, a(4)); err != nil {
			return err
		}
		if !canvas(key) {
			return checkFail(fmt.Sprintf("no GPU canvas with key %q", key))
		}
		h, err := checkWhole(at(1), a(1))
		if err != nil {
			return err
		}
		if e, ok := c.handles[uint64(h)]; ok && e.kind == kindContext && e.hasKey && e.key == key {
			return nil
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindContext, key: key, hasKey: true})

	case "buffer":
		w, err := checkWhole(at(2), a(2))
		if err != nil {
			return err
		}
		size, err := checkLimit(w, MaxBuffer, a(2))
		if err != nil {
			return err
		}
		if _, err := checkFlags(at(3), bufferUsageFlags, a(3)); err != nil {
			return err
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindBuffer, bytes: size})

	case "texture":
		w, err := checkWhole(at(2), a(2))
		if err != nil {
			return err
		}
		width, err := checkLimit(w, MaxDimension, a(2))
		if err != nil {
			return err
		}
		h, err := checkWhole(at(3), a(3))
		if err != nil {
			return err
		}
		height, err := checkLimit(h, MaxDimension, a(3))
		if err != nil {
			return err
		}
		l, err := checkWhole(at(4), a(4))
		if err != nil {
			return err
		}
		layers, err := checkLimit(l, MaxLayers, a(4))
		if err != nil {
			return err
		}
		format, err := checkOneOf(at(5), textureFormatNames, a(5))
		if err != nil {
			return err
		}
		if _, err := checkFlags(at(6), textureUsageFlags, a(6)); err != nil {
			return err
		}
		mips, err := checkWhole(at(7), a(7))
		if err != nil {
			return err
		}
		samp, err := checkSamples(at(8), a(8))
		if err != nil {
			return err
		}
		texel := textureFormats[format]
		tb := textureBytes(width, height, layers, texel, samp, mips)
		return c.create(at(1), a(1), &handleEntry{kind: kindTexture, bytes: tb})

	case "view":
		texture, err := checkWhole(at(2), a(2))
		if err != nil {
			return err
		}
		if _, err := c.find(at(2), a(2), kindTexture, kindContext); err != nil {
			return err
		}
		p := a(3)
		d, err := checkRecord(at(3), p)
		if err != nil {
			return err
		}
		if _, err := checkOneOf(d.get("dimension"), []string{"2d", "2d-array", "cube"}, p.fld("dimension")); err != nil {
			return err
		}
		for _, field := range []string{"baseMipLevel", "mipLevelCount", "baseArrayLayer", "arrayLayerCount"} {
			if _, err := checkWhole(d.get(field), p.fld(field)); err != nil {
				return err
			}
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindView, texture: texture})

	case "sampler":
		p := a(2)
		d, err := checkRecord(at(2), p)
		if err != nil {
			return err
		}
		for _, f := range []string{"addressModeU", "addressModeV", "addressModeW"} {
			if _, err := checkOneOf(d.get(f), []string{"clamp-to-edge", "repeat", "mirror-repeat"}, p.fld(f)); err != nil {
				return err
			}
		}
		for _, f := range []string{"magFilter", "minFilter", "mipmapFilter"} {
			if _, err := checkOneOf(d.get(f), []string{"nearest", "linear"}, p.fld(f)); err != nil {
				return err
			}
		}
		if _, err := checkFinite(d.get("lodMinClamp"), p.fld("lodMinClamp")); err != nil {
			return err
		}
		if _, err := checkFinite(d.get("lodMaxClamp"), p.fld("lodMaxClamp")); err != nil {
			return err
		}
		if !isNullArg(d.get("compare")) {
			if _, err := checkOneOf(d.get("compare"), compareNames, p.fld("compare")); err != nil {
				return err
			}
		}
		if _, err := checkWhole(d.get("maxAnisotropy"), p.fld("maxAnisotropy")); err != nil {
			return err
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindSampler})

	case "shader":
		src, err := checkText(at(2), a(2))
		if err != nil {
			return err
		}
		if _, err := checkLimit(float64(len(src)), MaxShader, a(2)); err != nil {
			return err
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindShader})

	case "bindGroupLayout":
		return c.checkBindGroupLayout(at(1), at(2), a(1), a(2))

	case "pipelineLayout":
		p := a(2)
		items, err := checkList(at(2), p, -1)
		if err != nil {
			return err
		}
		for i := range items {
			if _, err := c.find(&items[i], p.idx(i), kindBindGroupLayout); err != nil {
				return err
			}
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindPipelineLayout})

	case "renderPipeline":
		d, err := checkRecord(at(2), a(2))
		if err != nil {
			return err
		}
		if err := c.checkPipeline(d, a(2)); err != nil {
			return err
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindRenderPipeline})

	case "autoLayout":
		if _, err := c.find(at(2), a(2), kindRenderPipeline); err != nil {
			return err
		}
		if _, err := checkWhole(at(3), a(3)); err != nil {
			return err
		}
		return c.create(at(1), a(1), &handleEntry{kind: kindBindGroupLayout})

	case "bindGroup":
		return c.checkBindGroup(at(1), at(2), a(1), a(2))

	case "destroy":
		h, err := checkWhole(at(1), a(1))
		if err != nil {
			return err
		}
		if _, err := c.find(at(1), a(1), kindBuffer, kindTexture); err != nil {
			return err
		}
		c.free(h)
		return nil

	case "writeBuffer":
		if _, err := c.find(at(1), a(1), kindBuffer); err != nil {
			return err
		}
		if _, err := checkWhole(at(2), a(2)); err != nil {
			return err
		}
		off, err := checkWhole(at(3), a(3))
		if err != nil {
			return err
		}
		length, err := checkWhole(at(4), a(4))
		if err != nil {
			return err
		}
		return checkByteRange(off, length, bytes)

	case "writeTexture":
		if err := c.copied(at(1), a(1)); err != nil {
			return err
		}
		if _, err := checkWhole(at(2), a(2)); err != nil {
			return err
		}
		if err := checkTriple(at(3), a(3)); err != nil {
			return err
		}
		off, err := checkWhole(at(4), a(4))
		if err != nil {
			return err
		}
		length, err := checkWhole(at(5), a(5))
		if err != nil {
			return err
		}
		if err := checkByteRange(off, length, bytes); err != nil {
			return err
		}
		if _, err := checkWhole(at(6), a(6)); err != nil {
			return err
		}
		if !isNullArg(at(7)) {
			if _, err := checkWhole(at(7), a(7)); err != nil {
				return err
			}
		}
		return checkTriple(at(8), a(8))

	case "copyBufferToBuffer":
		if _, err := c.find(at(1), a(1), kindBuffer); err != nil {
			return err
		}
		if _, err := checkWhole(at(2), a(2)); err != nil {
			return err
		}
		if _, err := c.find(at(3), a(3), kindBuffer); err != nil {
			return err
		}
		if _, err := checkWhole(at(4), a(4)); err != nil {
			return err
		}
		_, err := checkWhole(at(5), a(5))
		return err

	case "copyBufferToTexture":
		if _, err := c.find(at(1), a(1), kindBuffer); err != nil {
			return err
		}
		if _, err := checkWhole(at(2), a(2)); err != nil {
			return err
		}
		if _, err := checkWhole(at(3), a(3)); err != nil {
			return err
		}
		if !isNullArg(at(4)) {
			if _, err := checkWhole(at(4), a(4)); err != nil {
				return err
			}
		}
		if err := c.copied(at(5), a(5)); err != nil {
			return err
		}
		if _, err := checkWhole(at(6), a(6)); err != nil {
			return err
		}
		if err := checkTriple(at(7), a(7)); err != nil {
			return err
		}
		return checkTriple(at(8), a(8))

	case "copyTextureToTexture":
		if err := c.copied(at(1), a(1)); err != nil {
			return err
		}
		if _, err := checkWhole(at(2), a(2)); err != nil {
			return err
		}
		if err := checkTriple(at(3), a(3)); err != nil {
			return err
		}
		if err := c.copied(at(4), a(4)); err != nil {
			return err
		}
		if _, err := checkWhole(at(5), a(5)); err != nil {
			return err
		}
		if err := checkTriple(at(6), a(6)); err != nil {
			return err
		}
		return checkTriple(at(7), a(7))

	case "setPipeline":
		_, err := c.find(at(1), a(1), kindRenderPipeline)
		return err

	case "setBindGroup":
		if _, err := checkWhole(at(1), a(1)); err != nil {
			return err
		}
		if _, err := c.find(at(2), a(2), kindBindGroup); err != nil {
			return err
		}
		p := a(3)
		items, err := checkList(at(3), p, -1)
		if err != nil {
			return err
		}
		for i := range items {
			if _, err := checkWhole(&items[i], p.idx(i)); err != nil {
				return err
			}
		}
		return nil

	case "setVertexBuffer":
		if _, err := checkWhole(at(1), a(1)); err != nil {
			return err
		}
		if _, err := c.find(at(2), a(2), kindBuffer); err != nil {
			return err
		}
		if _, err := checkWhole(at(3), a(3)); err != nil {
			return err
		}
		_, err := checkWholeOrAll(at(4), a(4))
		return err

	case "setIndexBuffer":
		if _, err := c.find(at(1), a(1), kindBuffer); err != nil {
			return err
		}
		if _, err := checkOneOf(at(2), []string{"uint16", "uint32"}, a(2)); err != nil {
			return err
		}
		if _, err := checkWhole(at(3), a(3)); err != nil {
			return err
		}
		_, err := checkWholeOrAll(at(4), a(4))
		return err

	case "setViewport":
		for i := 1; i <= 6; i++ {
			if _, err := checkFinite(at(i), a(i)); err != nil {
				return err
			}
		}
		return nil

	case "setScissorRect":
		for i := 1; i <= 4; i++ {
			if _, err := checkWhole(at(i), a(i)); err != nil {
				return err
			}
		}
		return nil

	case "draw", "drawIndexed":
		for i := 1; i < len(o); i++ {
			if name == "drawIndexed" && i == 4 {
				if _, err := checkInteger(at(i), a(i)); err != nil {
					return err
				}
			} else {
				if _, err := checkWhole(at(i), a(i)); err != nil {
					return err
				}
			}
		}
		c.draws++
		_, err := checkLimit(float64(c.draws), float64(MaxDraws), textPath("the number of draws in a frame"))
		return err

	case "submit":
		return nil
	}
	return nil
}

func (c *Checks) checkBindGroupLayout(hArg, dArg *Arg, hPath, arg valPath) error {
	// Validate each entry in the bind group layout descriptor.
	d, err := checkRecord(dArg, arg)
	if err != nil {
		return err
	}
	entriesPath := arg.fld("entries")
	entries, err := checkList(d.get("entries"), entriesPath, -1)
	if err != nil {
		return err
	}
	for i := range entries {
		p := entriesPath.idx(i)
		e, err := checkRecord(&entries[i], p)
		if err != nil {
			return err
		}
		if _, err := checkWhole(e.get("binding"), p.fld("binding")); err != nil {
			return err
		}
		if _, err := checkFlags(e.get("visibility"), stageFlags, p.fld("visibility")); err != nil {
			return err
		}
		present := 0
		for _, k := range []string{"buffer", "sampler", "texture"} {
			if !isNullArg(e.get(k)) {
				present++
			}
		}
		if present != 1 {
			return checkFail(fmt.Sprintf("%s needs exactly one of buffer, sampler and texture", p))
		}
		if !isNullArg(e.get("buffer")) {
			w := p.fld("buffer")
			b, err := checkRecord(e.get("buffer"), w)
			if err != nil {
				return err
			}
			if _, err := checkOneOf(b.get("type"), []string{"uniform", "storage", "read-only-storage"}, w.fld("type")); err != nil {
				return err
			}
			if _, err := checkBool(b.get("hasDynamicOffset"), w.fld("hasDynamicOffset")); err != nil {
				return err
			}
			if _, err := checkWhole(b.get("minBindingSize"), w.fld("minBindingSize")); err != nil {
				return err
			}
		}
		if !isNullArg(e.get("sampler")) {
			w := p.fld("sampler")
			s, err := checkRecord(e.get("sampler"), w)
			if err != nil {
				return err
			}
			if _, err := checkOneOf(s.get("type"), []string{"filtering", "non-filtering", "comparison"}, w.fld("type")); err != nil {
				return err
			}
		}
		if !isNullArg(e.get("texture")) {
			w := p.fld("texture")
			t, err := checkRecord(e.get("texture"), w)
			if err != nil {
				return err
			}
			if _, err := checkOneOf(t.get("sampleType"), []string{"float", "unfilterable-float", "depth", "sint", "uint"}, w.fld("sampleType")); err != nil {
				return err
			}
			if _, err := checkOneOf(t.get("viewDimension"), []string{"2d", "2d-array", "cube"}, w.fld("viewDimension")); err != nil {
				return err
			}
			if _, err := checkBool(t.get("multisampled"), w.fld("multisampled")); err != nil {
				return err
			}
		}
	}
	return c.create(hArg, hPath, &handleEntry{kind: kindBindGroupLayout})
}

func (c *Checks) checkBindGroup(hArg, dArg *Arg, hPath, arg valPath) error {
	// Validate bind group layout reference and resource bindings.
	d, err := checkRecord(dArg, arg)
	if err != nil {
		return err
	}
	if _, err := c.find(d.get("layout"), arg.fld("layout"), kindBindGroupLayout); err != nil {
		return err
	}
	entriesPath := arg.fld("entries")
	entries, err := checkList(d.get("entries"), entriesPath, -1)
	if err != nil {
		return err
	}
	for i := range entries {
		p := entriesPath.idx(i)
		e, err := checkRecord(&entries[i], p)
		if err != nil {
			return err
		}
		if _, err := checkWhole(e.get("binding"), p.fld("binding")); err != nil {
			return err
		}
		w := p.fld("resource")
		r, err := checkRecord(e.get("resource"), w)
		if err != nil {
			return err
		}
		switch {
		case r.has("buffer"):
			if _, err := c.find(r.get("buffer"), w.fld("buffer"), kindBuffer); err != nil {
				return err
			}
			if _, err := checkWhole(r.get("offset"), w.fld("offset")); err != nil {
				return err
			}
			if _, err := checkWholeOrAll(r.get("size"), w.fld("size")); err != nil {
				return err
			}
		case r.has("sampler"):
			if _, err := c.find(r.get("sampler"), w.fld("sampler"), kindSampler); err != nil {
				return err
			}
		case r.has("view"):
			vp := w.fld("view")
			found, err := c.find(r.get("view"), vp, kindView)
			if err != nil {
				return err
			}
			if err := c.notCanvas(found.texture, vp); err != nil {
				return err
			}
		default:
			return checkFail(fmt.Sprintf("%s must be a buffer binding, a sampler or a view", w))
		}
	}
	return c.create(hArg, hPath, &handleEntry{kind: kindBindGroup})
}

func (c *Checks) checkPipeline(d rec, at valPath) error {
	// Validate the pipeline layout.
	layoutArg := d.get("layout")
	if layoutArg == nil || layoutArg.Kind != ArgStr || layoutArg.S != "auto" {
		if _, err := c.find(layoutArg, at.fld("layout"), kindPipelineLayout); err != nil {
			return err
		}
	}

	// Validate the vertex module and entry point.
	vp := at.fld("vertex")
	vertex, err := checkRecord(d.get("vertex"), vp)
	if err != nil {
		return err
	}
	if _, err := c.find(vertex.get("module"), vp.fld("module"), kindShader); err != nil {
		return err
	}
	if !isNullArg(vertex.get("entryPoint")) {
		if _, err := checkText(vertex.get("entryPoint"), vp.fld("entryPoint")); err != nil {
			return err
		}
	}

	// Validate the vertex buffers and their attributes.
	bufsPath := vp.fld("buffers")
	bufs, err := checkList(vertex.get("buffers"), bufsPath, -1)
	if err != nil {
		return err
	}
	for i := range bufs {
		if isNullArg(&bufs[i]) {
			continue
		}
		bp := bufsPath.idx(i)
		b, err := checkRecord(&bufs[i], bp)
		if err != nil {
			return err
		}
		if _, err := checkWhole(b.get("arrayStride"), bp.fld("arrayStride")); err != nil {
			return err
		}
		if _, err := checkOneOf(b.get("stepMode"), []string{"vertex", "instance"}, bp.fld("stepMode")); err != nil {
			return err
		}
		attrsPath := bp.fld("attributes")
		attrs, err := checkList(b.get("attributes"), attrsPath, -1)
		if err != nil {
			return err
		}
		for j := range attrs {
			ap := attrsPath.idx(j)
			t, err := checkRecord(&attrs[j], ap)
			if err != nil {
				return err
			}
			if _, err := checkOneOf(t.get("format"), vertexFormats, ap.fld("format")); err != nil {
				return err
			}
			if _, err := checkWhole(t.get("offset"), ap.fld("offset")); err != nil {
				return err
			}
			if _, err := checkWhole(t.get("shaderLocation"), ap.fld("shaderLocation")); err != nil {
				return err
			}
		}
	}

	// Validate optional fragment stage and its color targets.
	if !isNullArg(d.get("fragment")) {
		fp := at.fld("fragment")
		fragment, err := checkRecord(d.get("fragment"), fp)
		if err != nil {
			return err
		}
		if _, err := c.find(fragment.get("module"), fp.fld("module"), kindShader); err != nil {
			return err
		}
		if !isNullArg(fragment.get("entryPoint")) {
			if _, err := checkText(fragment.get("entryPoint"), fp.fld("entryPoint")); err != nil {
				return err
			}
		}
		targetsPath := fp.fld("targets")
		targets, err := checkList(fragment.get("targets"), targetsPath, -1)
		if err != nil {
			return err
		}
		for i := range targets {
			if isNullArg(&targets[i]) {
				continue
			}
			tp := targetsPath.idx(i)
			t, err := checkRecord(&targets[i], tp)
			if err != nil {
				return err
			}
			if _, err := checkOneOf(t.get("format"), colorFormats, tp.fld("format")); err != nil {
				return err
			}
			if !isNullArg(t.get("blend")) {
				bp := tp.fld("blend")
				b, err := checkRecord(t.get("blend"), bp)
				if err != nil {
					return err
				}
				for _, part := range []string{"color", "alpha"} {
					w := bp.fld(part)
					comp, err := checkRecord(b.get(part), w)
					if err != nil {
						return err
					}
					if _, err := checkOneOf(comp.get("operation"), []string{"add", "subtract", "reverse-subtract", "min", "max"}, w.fld("operation")); err != nil {
						return err
					}
					if _, err := checkOneOf(comp.get("srcFactor"), blendFactors, w.fld("srcFactor")); err != nil {
						return err
					}
					if _, err := checkOneOf(comp.get("dstFactor"), blendFactors, w.fld("dstFactor")); err != nil {
						return err
					}
				}
			}
			mp := tp.fld("writeMask")
			wm, err := checkWhole(t.get("writeMask"), mp)
			if err != nil {
				return err
			}
			if _, err := checkLimit(wm, maxWriteMask, mp); err != nil {
				return err
			}
		}
	}

	// Validate the primitive state.
	pp := at.fld("primitive")
	prim, err := checkRecord(d.get("primitive"), pp)
	if err != nil {
		return err
	}
	if _, err := checkOneOf(prim.get("topology"), []string{"point-list", "line-list", "line-strip", "triangle-list", "triangle-strip"}, pp.fld("topology")); err != nil {
		return err
	}
	if !isNullArg(prim.get("stripIndexFormat")) {
		if _, err := checkOneOf(prim.get("stripIndexFormat"), []string{"uint16", "uint32"}, pp.fld("stripIndexFormat")); err != nil {
			return err
		}
	}
	if _, err := checkOneOf(prim.get("frontFace"), []string{"ccw", "cw"}, pp.fld("frontFace")); err != nil {
		return err
	}
	if _, err := checkOneOf(prim.get("cullMode"), []string{"none", "front", "back"}, pp.fld("cullMode")); err != nil {
		return err
	}

	// Validate the optional depth and stencil state.
	if !isNullArg(d.get("depthStencil")) {
		dp := at.fld("depthStencil")
		depth, err := checkRecord(d.get("depthStencil"), dp)
		if err != nil {
			return err
		}
		if _, err := checkOneOf(depth.get("format"), depthFormats, dp.fld("format")); err != nil {
			return err
		}
		if _, err := checkBool(depth.get("depthWriteEnabled"), dp.fld("depthWriteEnabled")); err != nil {
			return err
		}
		if _, err := checkOneOf(depth.get("depthCompare"), compareNames, dp.fld("depthCompare")); err != nil {
			return err
		}
	}

	// Validate the multisample state.
	mp := at.fld("multisample")
	ms, err := checkRecord(d.get("multisample"), mp)
	if err != nil {
		return err
	}
	if _, err := checkSamples(ms.get("count"), mp.fld("count")); err != nil {
		return err
	}
	if _, err := checkWhole(ms.get("mask"), mp.fld("mask")); err != nil {
		return err
	}
	_, err = checkBool(ms.get("alphaToCoverageEnabled"), mp.fld("alphaToCoverageEnabled"))
	return err
}

func (c *Checks) checkPass(v *Arg) error {
	// Validate the color attachments.
	at := argPath("pass", 1)
	d, err := checkRecord(v, at)
	if err != nil {
		return err
	}
	attPath := at.fld("colorAttachments")
	atts, err := checkList(d.get("colorAttachments"), attPath, -1)
	if err != nil {
		return err
	}
	for i := range atts {
		if isNullArg(&atts[i]) {
			continue
		}
		p := attPath.idx(i)
		col, err := checkRecord(&atts[i], p)
		if err != nil {
			return err
		}
		if _, err := c.find(col.get("view"), p.fld("view"), kindView); err != nil {
			return err
		}
		if !isNullArg(col.get("resolveTarget")) {
			if _, err := c.find(col.get("resolveTarget"), p.fld("resolveTarget"), kindView); err != nil {
				return err
			}
		}
		cp := p.fld("clearValue")
		clearVals, err := checkList(col.get("clearValue"), cp, 4)
		if err != nil {
			return err
		}
		for j := range clearVals {
			if _, err := checkFinite(&clearVals[j], cp.idx(j)); err != nil {
				return err
			}
		}
		if _, err := checkOneOf(col.get("loadOp"), []string{"load", "clear"}, p.fld("loadOp")); err != nil {
			return err
		}
		if _, err := checkOneOf(col.get("storeOp"), []string{"store", "discard"}, p.fld("storeOp")); err != nil {
			return err
		}
	}

	// Validate the optional depth and stencil attachment, then count the pass
	// against the pass limit.
	if !isNullArg(d.get("depthStencilAttachment")) {
		dp := at.fld("depthStencilAttachment")
		depth, err := checkRecord(d.get("depthStencilAttachment"), dp)
		if err != nil {
			return err
		}
		if _, err := c.find(depth.get("view"), dp.fld("view"), kindView); err != nil {
			return err
		}
		if !isNullArg(depth.get("depthClearValue")) {
			if _, err := checkFinite(depth.get("depthClearValue"), dp.fld("depthClearValue")); err != nil {
				return err
			}
		}
		if !isNullArg(depth.get("depthLoadOp")) {
			if _, err := checkOneOf(depth.get("depthLoadOp"), []string{"load", "clear"}, dp.fld("depthLoadOp")); err != nil {
				return err
			}
		}
		if !isNullArg(depth.get("depthStoreOp")) {
			if _, err := checkOneOf(depth.get("depthStoreOp"), []string{"store", "discard"}, dp.fld("depthStoreOp")); err != nil {
				return err
			}
		}
		if _, err := checkBool(depth.get("depthReadOnly"), dp.fld("depthReadOnly")); err != nil {
			return err
		}
	}
	c.passes++
	_, err = checkLimit(float64(c.passes), float64(MaxPasses), textPath("the number of render passes in a frame"))
	return err
}
