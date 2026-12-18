package vm

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// An error's stack is an own data property, not enumerable, ported from
// psychoscript's stack.rs. Its "    at" lines are fixed when the error is
// made: the Error constructors take the program's frames then, and a failure
// the VM raises gets them where it is first thrown (locateStack). Its
// "Name: message" header is formatted when the property is first read
// (fixStack), so a subclass constructor that sets this.name is in it. Until
// then the property holds the lines alone and has PropPendingStack among its
// flags; every read through getProp or OwnSlot formats it, and every write
// or definition replaces the property and drops the flag.

// stackLimit is how many frames a stack shows.
const stackLimit = 10

const (
	// maxAwaitHops bounds the async walk, as a forged saved state could make
	// the awaiting coroutines a cycle.
	maxAwaitHops = 100
	// maxFrameNameUnits is the most UTF-16 units of a name a stack line shows.
	maxFrameNameUnits = 200
	// anonymousName labels a frame whose function has no name.
	anonymousName = "<anonymous>"
	// programFile names the program's source in a stack line.
	programFile = "<program>"
)

// StackTrace returns the program frames on the stack as stack lines,
// innermost first, each at the instruction it is at, then "at async" lines
// for the async functions awaiting the one the stack started in, each at its
// await. Native frames and implicit constructors are left out, and at most
// stackLimit lines are shown.
func (v *Vm) StackTrace() string {
	var room [stackTraceRoom]byte
	return string(v.appendStackTrace(room[:0], 0, false))
}

// stackVal is StackTrace as a string value, built on the stack so a short
// trace is one copy into the string table's text block.
func (v *Vm) stackVal(top uint32, hasTop bool) Value {
	var room [stackTraceRoom]byte
	return v.BytesVal(v.appendStackTrace(room[:0], top, hasTop))
}

// stackTraceRoom is the size of the trace's stack buffer, room for several
// lines such as "    at f (<program>:12:34)".
const stackTraceRoom = 256

// appendStackTrace appends StackTrace's lines to trace, with the innermost
// line at offset top when hasTop is set: the part of its instruction a
// failure points at.
func (v *Vm) appendStackTrace(trace []byte, top uint32, hasTop bool) []byte {
	// List the synchronous frames, innermost first; callers pass a stack
	// buffer that holds a few lines.
	shown := 0
	for i := len(v.Frames) - 1; i >= 0 && shown < stackLimit; i-- {
		f := v.Frames[i]
		site, ok := frameSite(f)
		if !ok {
			continue
		}
		if shown == 0 && hasTop {
			site = top
		}
		name, named := v.nameOf(f.Func, v.frameCallee(f))
		trace = v.appendStackLine(trace, f.Func, site, name, named, false)
		shown++
	}

	// Follow the coroutines awaiting the outermost frame's, each at its await.
	if len(v.Frames) != 0 && v.Frames[0].Kind.Tag == FrameKindAsync {
		trace = v.awaitChain(trace, shown, v.Frames[0].Kind.Coroutine)
	}
	return trace
}

// awaitChain appends to trace, which shows shown lines, an "at async" line
// for each coroutine awaiting coroutine root's promise in turn, each at its
// await.
func (v *Vm) awaitChain(trace []byte, shown int, root uint32) []byte {
	for hops := 0; shown < stackLimit && hops < maxAwaitHops; hops++ {
		if int(root) >= len(v.Coroutines) || v.Coroutines[root].Promise == NoID {
			break
		}
		c, ok := v.awaiter(v.Coroutines[root].Promise)
		if !ok {
			break
		}
		root = c
		f, callee, ok := v.parkedFrame(c)
		if !ok {
			break
		}
		if site, ok := posAt(f.Func, f.PC-1); ok && !f.Func.Implicit {
			name, named := v.nameOf(f.Func, callee)
			trace = v.appendStackLine(trace, f.Func, site, name, named, true)
			shown++
		}
	}
	return trace
}

// posAt returns the source offset of instruction at of proto, if it has one.
func posAt(proto *FuncProto, at int) (uint32, bool) {
	if proto == nil || at < 0 || at >= len(proto.Pos) {
		return 0, false
	}
	return proto.Pos[at], true
}

// frameSite returns the site a frame shows: none for a native frame, an
// implicit constructor or a function of an internal prelude such as
// Array.fromAsync's, as psychoscript shows no built-in code.
func frameSite(f *Frame) (uint32, bool) {
	if f.Kind.Tag == FrameKindNative || f.Func == nil || f.Func.Implicit {
		return 0, false
	}
	return posAt(f.Func, max(f.PC-1, 0))
}

// FailureSite is the part of a member expression a failure points at, as
// psychoscript's bytecode Site: a base that cannot be read or called at the
// object, a key that cannot convert at the key, anything else at the
// instruction.
type FailureSite uint8

const (
	// SiteInstruction points at the instruction's own position.
	SiteInstruction FailureSite = iota
	// SiteObject points at the member's object, or a call's callee.
	SiteObject
	// SiteKey points at a computed member's key.
	SiteKey
)

// atSite marks the failure e as pointing at the part site of the member
// expression whose instruction raises it, and returns e.
func (v *Vm) atSite(e Value, site FailureSite) Value {
	if e.Kind == KindObj && int(e.Obj()) < v.Heap.Len() {
		if f := v.Heap.Get(e.Obj()).Failure(); f != nil {
			f.Site = site
		}
	}
	return e
}

// siteAt returns where part site of instruction at's member expression
// starts, when the compiler recorded one that differs from its position.
func (p *FuncProto) siteAt(at int, site FailureSite) (uint32, bool) {
	// Find the instruction's entry by binary search.
	if site == SiteInstruction || at < 0 {
		return 0, false
	}
	i := sort.Search(len(p.Sites), func(i int) bool { return int(p.Sites[i][0]) >= at })
	if i == len(p.Sites) || int(p.Sites[i][0]) != at {
		return 0, false
	}
	if site == SiteObject {
		return p.Sites[i][1], true
	}
	return p.Sites[i][2], true
}

// failureTop returns where a failure f raised by the innermost program
// frame's instruction points: the part of it f.Site names, else the
// instruction.
func (v *Vm) failureTop(f *Failure) (uint32, bool) {
	// The innermost frame with a site raised it; built-in frames have none.
	for i := len(v.Frames) - 1; i >= 0; i-- {
		fr := v.Frames[i]
		pos, ok := frameSite(fr)
		if !ok {
			continue
		}
		if f != nil {
			if s, ok := fr.Func.siteAt(max(fr.PC-1, 0), f.Site); ok {
				return s, true
			}
		}
		return pos, true
	}
	return 0, false
}

// frameCallee returns the function a running frame was called as: the slot
// below its this.
func (v *Vm) frameCallee(f *Frame) Value {
	if f.Base >= 0 && f.Base < len(v.Stack) {
		return v.Stack[f.Base]
	}
	return UndefValue()
}

// nameOf returns the name a frame of proto called as callee shows: the
// callee's name property, else the prototype's own name, else <anonymous>;
// false for the top-level body of the program or a module.
func (v *Vm) nameOf(proto *FuncProto, callee Value) (string, bool) {
	// An entry body is unnamed; a function reads its callee's name first.
	if proto.IsEntry {
		return "", false
	}
	var name string
	if callee.Kind == KindObj && v.IsCallable(callee) {
		if n := v.peek(callee.Obj(), v.Names.Name); n.Kind == KindStr {
			name = v.Text(n.Str())
		}
	} else {
		name = v.Atoms.Text(proto.Name)
	}
	if name == "" {
		return anonymousName, true
	}
	return name, true
}

// awaiter returns the coroutine awaiting promise p, by its first await
// reaction.
func (v *Vm) awaiter(p Id) (uint32, bool) {
	// Find the promise's payload, then its first await reaction.
	if p == NoID || int(p) >= v.Heap.Len() {
		return 0, false
	}
	pd := v.Heap.Get(p).Promise()
	if pd == nil {
		return 0, false
	}
	for _, r := range pd.Reactions {
		if r.Kind == ReactionAwait {
			return r.Coroutine, true
		}
	}
	return 0, false
}

// parkedFrame returns the frame coroutine c waits in and the function it
// was called as.
func (v *Vm) parkedFrame(c uint32) (*Frame, Value, bool) {
	// Find the coroutine's saved frame; slot 0 of its stack is the callee.
	if int(c) >= len(v.Coroutines) {
		return nil, Value{}, false
	}
	saved := v.Coroutines[c].Saved
	if saved == nil || !saved.Parked || saved.Frame.Func == nil {
		return nil, Value{}, false
	}
	callee := UndefValue()
	if len(saved.Stack) > 0 {
		callee = saved.Stack[0]
	}
	return saved.Frame, callee, true
}

// appendStackLine appends one stack line for offset in proto's source to
// trace: "at name (<program>:line:col)", or "at <program>:line:col" unnamed,
// with "async " after "at" for a frame awaiting the one above it. A name is
// cut to one line of at most 200 UTF-16 units, so it cannot make lines of its
// own. It appends the parts in place rather than joining strings.
func (v *Vm) appendStackLine(trace []byte, proto *FuncProto, offset uint32, name string, named, awaiting bool) []byte {
	// Locate the line and column, then write the line.
	line, col := uint32(1), uint32(1)
	if proto.Src != nil {
		line, col = v.lineCol(proto.Src, offset)
	}
	trace = append(trace, "\n    at "...)
	if awaiting {
		trace = append(trace, "async "...)
	}
	if named {
		trace = append(trace, frameLabel(name)...)
		trace = append(trace, " ("...)
	}

	// Append the place, closing the parenthesis a name opened.
	trace = append(trace, programFile...)
	trace = append(trace, ':')
	trace = strconv.AppendUint(trace, uint64(line), 10)
	trace = append(trace, ':')
	trace = strconv.AppendUint(trace, uint64(col), 10)
	if named {
		trace = append(trace, ')')
	}
	return trace
}

// lineCol returns the 1-based line and UTF-16 column of byte offset in the
// program text src: a binary search of its line starts, then a count of the
// UTF-16 units before offset on that line.
func (v *Vm) lineCol(src *string, offset uint32) (uint32, uint32) {
	// Answer the offset located last from the entry; program text is fixed,
	// so its position cannot change.
	if e := &v.lastLineCol; e.src == src && e.offset == offset {
		return e.line, e.col
	}

	// Find the last line starting at or before offset.
	code := *src
	end := min(int(offset), len(code))
	starts := v.lineStartsOf(src)
	i := sort.Search(len(starts), func(i int) bool { return int(starts[i]) > end }) - 1
	col := uint32(1)
	for _, r := range code[starts[i]:end] {
		col++
		if r >= 0x10000 {
			col++
		}
	}
	v.lastLineCol = lineColEntry{src: src, offset: offset, line: uint32(i + 1), col: col}
	return uint32(i + 1), col
}

// lineColEntry is a located offset: its program text, the offset, and its
// 1-based line and UTF-16 column.
type lineColEntry struct {
	src               *string
	offset, line, col uint32
}

// lineStartsOf returns the byte offset of each line start in src, the first
// 0, computed once per program text and kept for the VM's life. Only LF ends
// a line, as psychoscript's line_col counts lines for every position it
// reports: a lone CR, U+2028 and U+2029 stay on their line and count as one
// column each, though the language treats them as line terminators.
func (v *Vm) lineStartsOf(src *string) []uint32 {
	// Reuse the index of a text seen before.
	if starts, ok := v.lineStarts[src]; ok {
		return starts
	}

	// Record the offset after each LF.
	code := *src
	starts := []uint32{0}
	for i := 0; i < len(code); i++ {
		if code[i] == '\n' {
			starts = append(starts, uint32(i+1))
		}
	}
	if v.lineStarts == nil {
		v.lineStarts = make(map[*string][]uint32)
	}
	v.lineStarts[src] = starts
	return starts
}

// frameLabel cuts name to 200 UTF-16 units and turns line terminators into
// spaces.
func frameLabel(name string) string {
	// An ASCII name within the limit and without a line break is its own
	// label: its bytes are its UTF-16 units.
	if len(name) <= maxFrameNameUnits && plainLabel(name) {
		return name
	}
	units := utf16.Encode([]rune(name))
	if len(units) > maxFrameNameUnits {
		units = units[:maxFrameNameUnits]
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', '\u2028', '\u2029':
			return ' '
		}
		return r
	}, string(utf16.Decode(units)))
}

// plainLabel reports whether name is ASCII without CR or LF.
func plainLabel(name string) bool {
	for i := 0; i < len(name); i++ {
		if c := name[i]; c >= 0x80 || c == '\r' || c == '\n' {
			return false
		}
	}
	return true
}

// peek reads key on id's prototype chain without running program code: a
// getter reads as undefined.
func (v *Vm) peek(id Id, key Atom) Value {
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); cur = v.Heap.Get(cur).Proto {
		obj := v.Heap.Get(cur)
		if p, ok := obj.Props.Get(key); ok {
			if p.IsAccessor() {
				return UndefValue()
			}
			return p.Value
		}
		if val, ok := v.funcVirtual(obj, key); ok {
			return val
		}
	}
	return UndefValue()
}

// quietText is a primitive's text, or "" for a symbol or an object, whose
// conversion would run program code.
func (v *Vm) quietText(val Value) string {
	if val.Kind == KindObj || val.Kind == KindSym {
		return ""
	}
	s, err := v.ToString(val)
	if err != nil {
		return ""
	}
	return s
}

// errorHeader formats error id's "name: message" header as psychoscript's
// error_parts does, reading data properties only: an undefined name is
// "Error", an undefined message empty, and an empty part is left out.
func (v *Vm) errorHeader(id Id) string {
	// Read the name and message without running code, then join them.
	name, msg := "Error", ""
	if n := v.peek(id, v.Names.Name); n.Kind != KindUndef {
		name = v.quietText(n)
	}
	if m := v.peek(id, v.Names.Message); m.Kind != KindUndef {
		msg = v.quietText(m)
	}
	switch {
	case msg == "":
		return name
	case name == "":
		return msg
	}
	return name + ": " + msg
}

// addStack gives the new error id its pending stack, whose lines are trace,
// after the properties it has so far.
func (v *Vm) addStack(id Id, trace Value) {
	v.Heap.Get(id).Props.PushNew(v.Names.Stack, trace, PropHidden|PropPendingStack)
}

// locateStack gives a thrown error whose pending stack has no lines yet the
// program's frames where it is thrown, as psychoscript's locate_top does for
// a failure at the instruction that raised it.
func (v *Vm) locateStack(e Value) {
	// Only an error object's own pending stack without lines is located.
	if e.Kind != KindObj || int(e.Obj()) >= v.Heap.Len() {
		return
	}
	obj := v.Heap.Get(e.Obj())
	if obj.Kind != ObjError {
		return
	}
	if f := obj.Failure(); f != nil && f.Host && f.Offset == nil {
		// A host failure's lines are the handler's that catches it.
		return
	}
	p, ok := obj.Props.Get(v.Names.Stack)
	if !ok || p.Flags&PropPendingStack == 0 || p.Value.Kind != KindStr || v.Text(p.Value.Str()) != "" {
		return
	}

	// Compute the trace first: reading callee names cannot move the property.
	top, hasTop := v.failureTop(obj.Failure())
	var room [stackTraceRoom]byte
	trace := v.appendStackTrace(room[:0], top, hasTop)
	if len(trace) == 0 {
		return
	}
	if p, ok := v.Heap.Get(e.Obj()).Props.Get(v.Names.Stack); ok && p.Flags&PropPendingStack != 0 {
		p.Value = v.BytesVal(trace)
	}
}

// CallSite is where the program called a host function: the innermost
// program frame's function and the source offset of its call.
type CallSite struct {
	// Func is the function whose source holds the call.
	Func *FuncProto
	// Offset is the call's source offset in Func's source.
	Offset uint32
}

// CallSite returns where the innermost program frame is, which during a
// native call is the call, or false when no program frame has a site.
func (v *Vm) CallSite() (CallSite, bool) {
	return v.callSiteBelow(len(v.Frames))
}

// callSiteBelow is CallSite for the frames below the first n: the caller's
// call when the top frame is an async function making its promise late.
func (v *Vm) callSiteBelow(n int) (CallSite, bool) {
	for i := n - 1; i >= 0; i-- {
		if pos, ok := frameSite(v.Frames[i]); ok {
			return CallSite{Func: v.Frames[i].Func, Offset: pos}, true
		}
	}
	return CallSite{}, false
}

// LocateAt gives error e, made but not yet thrown and with no stack lines,
// the program's frames where it is, as a throw there would.
func (v *Vm) LocateAt(e Value) { v.locateStack(e) }

// LocateSettled gives failure e, made with no stack lines when a host call
// made at site settles promise settled, the lines psychoscript's
// stack_trace_at gives a settled call: the call's line, named by the
// function awaiting the promise when that function is parked at the call,
// then the coroutines awaiting it; else the call's line alone. A plain
// error with no failure record keeps no lines, as the reference's does.
func (v *Vm) LocateSettled(e Value, site CallSite, settled Id) {
	// Only a failure's own pending stack without lines is located.
	if e.Kind != KindObj || int(e.Obj()) >= v.Heap.Len() || site.Func == nil {
		return
	}
	obj := v.Heap.Get(e.Obj())
	f := obj.Failure()
	if obj.Kind != ObjError || f == nil || f.Offset != nil {
		return
	}
	p, ok := obj.Props.Get(v.Names.Stack)
	if !ok || p.Flags&PropPendingStack == 0 || p.Value.Kind != KindStr || v.Text(p.Value.Str()) != "" {
		return
	}

	// Record the site and the lines.
	trace := v.settledTrace(site, settled)
	off := site.Offset
	f.Offset = &off
	if p, ok := v.Heap.Get(e.Obj()).Props.Get(v.Names.Stack); ok {
		p.Value = v.StrVal(trace)
	}
}

// settledTrace returns the lines psychoscript's stack_trace_at gives a host
// call made at site that settles promise settled: the call's line, named by
// the function awaiting the promise when that function is parked at the
// call, then the coroutines awaiting it; else the call's line alone.
func (v *Vm) settledTrace(site CallSite, settled Id) string {
	// Name the line by the awaiting function parked at the call.
	var trace []byte
	if c, ok := v.awaiter(settled); ok {
		if fr, callee, ok := v.parkedFrame(c); ok && fr.Func == site.Func {
			if pos, ok := posAt(fr.Func, fr.PC-2); ok && pos == site.Offset {
				name, named := v.nameOf(fr.Func, callee)
				trace = v.appendStackLine(trace, fr.Func, site.Offset, name, named, false)
				trace = v.awaitChain(trace, 1, c)
			}
		}
	}
	if len(trace) == 0 {
		trace = v.appendStackLine(trace, site.Func, site.Offset, "", false, false)
	}
	return string(trace)
}

// rejectedAt locates failure e, rejecting promise p made at site, when it
// has no site yet, as psychoscript's rejected_at: a host failure's stack
// becomes the lines there whatever it held, another failure's pending stack
// without lines gets them. Values that are not failures keep theirs.
func (v *Vm) rejectedAt(p Id, e Value, site CallSite) {
	// Only a failure no site has located yet is located at the promise's.
	f := v.failureOf(e)
	if f == nil || f.Offset != nil || site.Func == nil {
		return
	}
	if f.Host {
		v.HostFailureAt(e, site, p)
		return
	}

	// Another failure keeps lines it has, but takes the site.
	v.LocateSettled(e, site, p)
	if f := v.failureOf(e); f != nil && f.Offset == nil {
		off := site.Offset
		f.Offset = &off
	}
}

// failureOf returns the failure record of error e, or nil when e is not an
// error the VM or a host made.
func (v *Vm) failureOf(e Value) *Failure {
	if e.Kind != KindObj || int(e.Obj()) >= v.Heap.Len() {
		return nil
	}
	if obj := v.Heap.Get(e.Obj()); obj.Kind == ObjError {
		return obj.Failure()
	}
	return nil
}

// HostFailureAt gives host failure e, not located yet, the program's stack
// at site, as psychoscript's host_failure_stack: with settled, the promise a
// call at site settles while the program is elsewhere, the lines
// settledTrace gives; without it (NoID), the running frames with the
// innermost at site. Its stack becomes those lines whatever it held.
func (v *Vm) HostFailureAt(e Value, site CallSite, settled Id) {
	// Only a host failure not located yet takes the site's lines.
	f := v.failureOf(e)
	if f == nil || !f.Host || f.Offset != nil || site.Func == nil {
		return
	}
	trace := ""
	if settled == NoID {
		trace = string(v.appendStackTrace(nil, site.Offset, true))
	} else {
		trace = v.settledTrace(site, settled)
	}

	// Record the site, then replace the stack's value, keeping its flags.
	off := site.Offset
	f.Offset = &off
	if q, ok := v.Heap.Get(e.Obj()).Props.Get(v.Names.Stack); ok && !q.IsAccessor() {
		q.Value = v.StrVal(trace)
	}
}

// unlocatedHost returns the stack property of e when e is a host failure
// no site has located, whose stack psychoscript leaves undefined until a
// handler catches it (stack_at_handler): IsoJS holds it as a pending stack
// without lines.
func (v *Vm) unlocatedHost(e Value) (*Prop, bool) {
	// A host failure without a site, its stack still pending and empty.
	f := v.failureOf(e)
	if f == nil || !f.Host || f.Offset != nil {
		return nil, false
	}
	p, ok := v.Heap.Get(e.Obj()).Props.Get(v.Names.Stack)
	if !ok || p.Flags&PropPendingStack == 0 || p.Value.Kind != KindStr || v.Text(p.Value.Str()) != "" {
		return nil, false
	}
	return p, true
}

// ReceiveHostFailure makes host failure e, which program code receives in
// a handler or as a promise's rejection, the program's own error, as
// psychoscript's receive_host_failure: thrown again, it fails as a plain
// Error does, its kind and suggestions left behind.
func (v *Vm) ReceiveHostFailure(e Value) {
	if f := v.failureOf(e); f != nil && f.Host {
		v.Heap.Get(e.Obj()).SetFailure(nil)
		delete(v.Host.Suggestions, e.Obj())
	}
}

// programHandler reports whether handler h runs program code, a closure or
// a function bound to one, rather than a built-in's internal reaction.
// Bound targets are fixed when made, so the walk cannot cycle.
func (v *Vm) programHandler(h Value) bool {
	for h.Kind == KindObj && int(h.Obj()) < v.Heap.Len() {
		obj := v.Heap.Get(h.Obj())
		if obj.Kind != ObjBound {
			return obj.Kind == ObjClosure
		}
		h = obj.Bound().Target
	}
	return false
}

// stackCaught names, in an unlocated host failure e that a handler of
// frame f catches, the frame's site, where the program observed it, as
// psychoscript's stack_caught.
func (v *Vm) stackCaught(e Value, f *Frame) {
	// A native frame has no site to name.
	if _, ok := v.unlocatedHost(e); !ok || f.Kind.Tag == FrameKindNative || f.Func == nil {
		return
	}
	site, ok := posAt(f.Func, max(f.PC-1, 0))
	if !ok {
		return
	}

	// Format the line before touching the property again.
	line := string(v.appendStackLine(nil, f.Func, site, "", false, false))
	if p, ok := v.unlocatedHost(e); ok {
		p.Value = v.StrVal(line)
	}
}

// fixStack formats the pending stack property p of error id at its first
// read: its header, then its lines. The result is its value from then on.
func (v *Vm) fixStack(id Id, p *Prop) Value {
	// Format the header before touching p again: it reads only data
	// properties, which neither run code nor move the table.
	lines := ""
	if p.Value.Kind == KindStr {
		lines = v.Text(p.Value.Str())
	}
	text := v.StrVal(v.errorHeader(id) + lines)
	if q, ok := v.Heap.Get(id).Props.Get(v.Names.Stack); ok {
		q.Value = text
		q.Flags &^= PropPendingStack
	}
	return text
}

// FixedStack returns error id's own stack value, formatting a pending one,
// for readers outside the VM that look at the property directly.
func (v *Vm) FixedStack(id Id) (Value, bool) {
	p, ok := v.Heap.Get(id).Props.Get(v.Names.Stack)
	if !ok || p.IsAccessor() {
		return Value{}, false
	}
	if p.Flags&PropPendingStack != 0 {
		return v.fixStack(id, p), true
	}
	return p.Value, true
}
