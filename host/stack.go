package host

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// An error's stack is an own data property, not enumerable, whose "    at"
// lines are fixed when the error is made and whose "Name: message" header is
// formatted when it is first read, so a subclass constructor that sets
// this.name is in the header. Until then the property holds the lines alone
// and has PropPendingStack among its flags; any read formats it (FixStack), a
// write replaces it.

// StackLimit is how many frames a stack shows.
const StackLimit = 10

const (
	// maxAwaitHops bounds the async walk, as a forged saved state could make
	// the awaiting coroutines a cycle.
	maxAwaitHops = 100
	// maxFrameNameUnits is the most UTF-16 units of a name a stack line shows.
	maxFrameNameUnits = 200
	// anonymousName labels a frame whose function has no name.
	anonymousName = "<anonymous>"
	// defaultErrorName is the header name of an error without one.
	defaultErrorName = "Error"
)

// SameValue reports whether a and b are the same value, as a throw goes on
// with it: numbers compare by their bits, except that every NaN is the same.
func SameValue(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValNum:
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		return math.Float64bits(a.Num) == math.Float64bits(b.Num)
	case ValBool:
		return a.Bool == b.Bool
	case ValStr, ValObj, ValSym, ValBig:
		return a.Ref == b.Ref
	default:
		return true
	}
}

// LineColWithOffset returns the 1-based line and UTF-16 column of byte offset
// in code, less lineOffset wrapper lines (a line inside the wrapper is line 1).
func LineColWithOffset(code string, offset, lineOffset uint32) (uint32, uint32) {
	// Count lines and columns up to the offset, clamped to the source.
	end := min(int(offset), len(code))
	line, column := uint32(1), uint32(1)

	// Count line terminators and the columns since the last one.
	for i := 0; i < end; {
		if b := code[i]; b < utf8.RuneSelf {
			switch b {
			case '\r':
				if i+1 < end && code[i+1] == '\n' {
					// CRLF ends one line; its LF is counted next.
					column++
				} else {
					line++
					column = 1
				}
			case '\n':
				line++
				column = 1
			default:
				column++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(code[i:])
		switch {
		case r == '\u2028' || r == '\u2029':
			line++
			column = 1
		case r >= 0x10000:
			column += 2
		default:
			column++
		}
		i += size
	}
	if line > lineOffset {
		return line - lineOffset, column
	}
	return 1, column
}

// sourceInfo returns the file name, text and wrapper line count of source:
// 0 is the program, n the module loaded n-th.
func (vm *VM) sourceInfo(source uint32) (string, string, uint32) {
	if source == 0 || int(source) > len(vm.Loaded) {
		return vm.FileName, vm.Code, vm.LineOffset
	}
	m := &vm.Loaded[source-1]
	return m.Name, m.Code, m.LineOffset
}

// inProgram reports whether offset is in the program's own lines, rather than
// lines the host wrapped around them.
func (vm *VM) inProgram(offset uint32) bool {
	span := vm.ProgramSpan
	return span == nil || (offset >= span.Start && offset < span.End)
}

// posAt returns the source offset of instruction at of proto, if any.
func posAt(proto *FuncProto, at int) (uint32, bool) {
	if proto == nil || at < 0 {
		return 0, false
	}
	pos := proto.meta().Pos
	if at >= len(pos) {
		return 0, false
	}
	return pos[at], true
}

// shownSite reports whether a site of source is one a stack shows.
func (vm *VM) shownSite(source, site uint32) bool {
	return source != 0 || vm.inProgram(site)
}

// CallLocation returns the site the innermost program frame is at, if any.
func (vm *VM) CallLocation() (CallSite, bool) {
	for i := len(vm.Frames) - 1; i >= 0; i-- {
		f := &vm.Frames[i]
		if f.Kind == FrameNative || f.Kind == FrameHost || f.Proto == nil {
			continue
		}
		if at, ok := posAt(f.Proto, int(f.PC)-1); ok {
			return NewCallSite(at, f.Proto.Source()), true
		}
		return CallSite{}, false
	}
	return CallSite{}, false
}

// StackTrace returns the program frames on the stack as stack lines, innermost
// first, followed by "at async" lines for the coroutines awaiting the one the
// stack started in.
func (vm *VM) StackTrace() string { return vm.StackTraceAt(nil, 0) }

// StackTraceAt is StackTrace for a failure at siteOffset in source: the offset
// stands for the innermost frame's site, or is the only line when that frame
// is not where it happened.
func (vm *VM) StackTraceAt(siteOffset *uint32, source uint32) string {
	return vm.StackTraceSettled(siteOffset, source, NoID)
}

// StackTraceSettled is StackTraceAt for a host call at top that settles the
// promise settled (NoID for none) while the program is elsewhere: the stack
// starts at the frame awaiting it, when that frame awaits the call at top.
func (vm *VM) StackTraceSettled(top *uint32, topSource uint32, settled ID) string {
	// Collect the trace text and count the frames shown.
	var trace strings.Builder
	shown := 0

	// root is the coroutine whose promise the async walk follows.
	root, hasRoot := uint32(0), false

	// Without a settled promise, list the synchronous frames, innermost first.
	if settled == NoID {
		// Sync frames, innermost first.
		for i := len(vm.Frames) - 1; i >= 0 && shown < StackLimit; i-- {
			f := &vm.Frames[i]
			site, ok := vm.frameSite(f)
			if !ok {
				continue
			}
			source := f.Proto.Source()
			if shown == 0 && top != nil && (source != topSource || !vm.frameEncloses(i, *top)) {
				return vm.StackLine(*top, "", topSource)
			}
			at := site
			if shown == 0 && top != nil {
				at = *top
			}
			name, named := vm.frameName(i)
			trace.WriteString(vm.stackLineAs(at, name, named, false, source))
			shown++
		}
		if len(vm.Frames) > 0 && vm.Frames[0].Kind == FrameAsync {
			root, hasRoot = vm.Frames[0].Coroutine, true
		}
	} else if top != nil {
		// The frame awaiting the settled promise, when it awaits the call at top.
		if c, ok := vm.awaiter(settled); ok {
			if proto, pc, callee, ok := vm.parkedFrame(c); ok && proto.Source() == topSource {
				if at, ok := posAt(proto, int(pc)-2); ok && at == *top {
					if vm.shownSite(proto.Source(), *top) {
						name, named := vm.nameOf(proto, callee)
						trace.WriteString(vm.stackLineAs(*top, name, named, false, proto.Source()))
						shown++
					}
					root, hasRoot = c, true
				}
			}
		}
	}

	// The async functions awaiting the root, each at its await.
	for hops := 0; shown < StackLimit && hops < maxAwaitHops && hasRoot; hops++ {
		if int(root) >= len(vm.Coroutines) || vm.Coroutines[root].Promise == NoID {
			break
		}
		root, hasRoot = vm.awaiter(vm.Coroutines[root].Promise)
		if !hasRoot {
			break
		}
		proto, pc, callee, ok := vm.parkedFrame(root)
		if !ok {
			break
		}
		if site, ok := posAt(proto, int(pc)-1); ok && vm.shownSite(proto.Source(), site) {
			name, named := vm.nameOf(proto, callee)
			trace.WriteString(vm.stackLineAs(site, name, named, true, proto.Source()))
			shown++
		}
	}
	if top != nil && shown == 0 {
		return vm.StackLine(*top, "", topSource)
	}
	return trace.String()
}

// frameSite returns a frame's site for a stack: none for a native frame,
// built-in code, an implicit constructor, or the host's lines.
func (vm *VM) frameSite(f *Frame) (uint32, bool) {
	if f.Kind == FrameNative || f.Kind == FrameHost || f.Proto == nil || f.Proto.Implicit {
		return 0, false
	}
	site, ok := posAt(f.Proto, max(int(f.PC)-1, 0))
	if !ok || !vm.shownSite(f.Proto.Source(), site) {
		return 0, false
	}
	return site, true
}

// frameEncloses reports whether a failure at top happened in frame i: at the
// instruction it is at, a part of it, or the call an await there awaits.
func (vm *VM) frameEncloses(i int, top uint32) bool {
	// Check the frame's call position against top.
	f := &vm.Frames[i]
	at := max(int(f.PC)-1, 0)
	if pos, ok := posAt(f.Proto, at); ok && pos == top {
		return true
	}
	for _, s := range []Site{SiteObject, SiteKey} {
		if pos, ok := f.Proto.Site(at, s); ok && pos == top {
			return true
		}
	}
	if at > 0 && at < len(f.Proto.Code) && f.Proto.Code[at].Code == OpAwait {
		pos, ok := posAt(f.Proto, at-1)
		return ok && pos == top
	}
	return false
}

// frameName returns the name frame i shows; false for the program's own or a
// module's top-level entry.
func (vm *VM) frameName(i int) (string, bool) {
	f := &vm.Frames[i]
	callee := UndefValue()
	if f.Callee != NoID {
		callee = ObjValue(f.Callee)
	} else if base := int(f.Base) - 2; base >= 0 && base < len(vm.Stack) {
		callee = vm.Stack[base]
	}
	return vm.nameOf(f.Proto, callee)
}

// nameOf returns the name a frame of proto called as callee shows: the
// callee's name property, else the function's own name, else <anonymous>.
func (vm *VM) nameOf(proto *FuncProto, callee Value) (string, bool) {
	// Program bodies and module entries have no name of their own.
	if proto == nil || proto.IsProgram || proto.IsModuleEntry {
		return "", false
	}
	var name string
	if id, ok := callee.AsObj(); ok && vm.IsCallable(callee) {
		name = vm.Text(vm.peek(id, vm.Names.Name))
	} else {
		name = vm.Atoms.AtomStr(proto.Name)
	}
	if name == "" {
		return anonymousName, true
	}
	return name, true
}

// peek reads a data property of id or its prototypes without running code; a
// getter reads as undefined.
func (vm *VM) peek(id ID, key Atom) Value {
	p, ok := vm.Lookup(id, key)
	if !ok || p.Flags.Has(PropAccessor) {
		return UndefValue()
	}
	return p.Value
}

// awaiter returns the coroutine awaiting promise p, by its first await reaction.
func (vm *VM) awaiter(p ID) (uint32, bool) {
	o := vm.GetObj(p)
	if o == nil || o.Promise == nil {
		return 0, false
	}
	for _, r := range o.Promise.Reactions {
		if r.Kind == ReactionAwait {
			return r.Coroutine, true
		}
	}
	return 0, false
}

// parkedFrame returns the frame coroutine c waits in: its function, its pc and
// its callee.
func (vm *VM) parkedFrame(c uint32) (*FuncProto, uint32, Value, bool) {
	// Look up the coroutine's saved state; an unknown coroutine has none.
	if int(c) >= len(vm.Coroutines) {
		return nil, 0, Value{}, false
	}
	saved := vm.Coroutines[c].Saved
	if saved == nil || len(saved.Frames) == 0 {
		return nil, 0, Value{}, false
	}
	f := &saved.Frames[len(saved.Frames)-1]
	if f.Proto == nil {
		return nil, 0, Value{}, false
	}
	callee := UndefValue()
	if f.Callee != NoID {
		callee = ObjValue(f.Callee)
	} else if len(saved.Stack) > 0 {
		callee = saved.Stack[0]
	}
	return f.Proto, f.PC, callee, true
}

// StackLine returns one stack line for a site of the program or a module:
// "at name (file:line:col)", or "at file:line:col" when name is empty.
func (vm *VM) StackLine(offset uint32, name string, source uint32) string {
	return vm.stackLineAs(offset, name, name != "", false, source)
}

// stackLineAs is StackLine with "async" after "at" for a frame awaiting the
// one above it. A name is cut to one line of at most 200 UTF-16 units, so it
// cannot make lines of its own.
func (vm *VM) stackLineAs(offset uint32, name string, named, awaiting bool, source uint32) string {
	// Locate the line and column in the frame's source and build the location text.
	file, code, lineOffset := vm.sourceInfo(source)
	line, column := LineColWithOffset(code, offset, lineOffset)
	at := ""
	if awaiting {
		at = "async "
	}
	place := file + ":" + uitoa(line) + ":" + uitoa(column)
	if !named {
		return "\n    at " + at + place
	}
	return "\n    at " + at + frameLabel(name) + " (" + place + ")"
}

// frameLabel cuts name to 200 UTF-16 units and turns line terminators into spaces.
func frameLabel(name string) string {
	// Keep a short ASCII name that has no line terminator.
	if len(name) <= maxFrameNameUnits && !strings.ContainsFunc(name, func(r rune) bool {
		return r >= utf8.RuneSelf || r == '\r' || r == '\n'
	}) {
		return name
	}

	// Cut the name by UTF-16 units, then replace its line terminators.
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

// uitoa formats n in decimal.
func uitoa(n uint32) string { return strconv.FormatUint(uint64(n), 10) }

// errorObj returns id's object when it is an error, else nil.
func (vm *VM) errorObj(id ID) *Obj {
	if o := vm.GetObj(id); o != nil && o.Kind == KindError {
		return o
	}
	return nil
}

// AddStack gives the new error id its stack, whose lines are trace, after
// the properties it has so far.
func (vm *VM) AddStack(id ID, trace string) {
	if o := vm.GetObj(id); o != nil {
		o.Put(vm.Names.Stack, vm.NewString(trace), PropHidden|PropPendingStack)
	}
}

// setStackValue replaces the value of id's own stack property, if it has one.
func (vm *VM) setStackValue(id ID, v Value) {
	o := vm.GetObj(id)
	if o == nil {
		return
	}
	if i, ok := o.Find(vm.Names.Stack); ok {
		o.Props[i].Value = v
	}
}

// HostFailureStack returns the formatted stack of a failure a host function
// raised at siteOffset in source: its "name: message" header, then the
// program's stack there.
func (vm *VM) HostFailureStack(name, message string, siteOffset *uint32, source uint32) string {
	return errorHeader(name, message) + vm.StackTraceAt(siteOffset, source)
}

// LocateHostFailure locates the host failure id made at a call at offset in
// source and gives it the program's stack there (see StackTraceSettled).
func (vm *VM) LocateHostFailure(id ID, offset, source uint32, settled ID) {
	line := vm.StackTraceSettled(&offset, source, settled)
	if o := vm.errorObj(id); o != nil && o.Failure != nil {
		o.Failure.Offset, o.Failure.HasOffset = offset, true
		o.Failure.Source = source
		o.Failure.Trace, o.Failure.HasTrace = line, true
	}
	if o := vm.GetObj(id); o != nil {
		if _, ok := o.Find(vm.Names.Stack); ok {
			vm.setStackValue(id, vm.NewString(line))
		}
	}
}

// SeeThrown records that the run sees e thrown, where it was first thrown
// unless that is known already. A value that is not an error gets the
// program's stack there; an error made with no failure info gets its lines.
func (vm *VM) SeeThrown(e Value) {
	// Remember the thrown value and where it was thrown unless it is already the last one.
	if vm.LastThrown == nil || !SameValue(vm.LastThrown.Value, e) {
		site, ok := vm.CallLocation()
		vm.LastThrown = &Thrown{Value: e, Site: site, HasSite: ok}
	}
	t := vm.LastThrown
	if !t.HasSite {
		return
	}

	// Errors carry their own stack; other values keep the trace on the record.
	offset, source := t.Site.Offset(), t.Site.Source()
	if id, ok := e.AsObj(); ok {
		if o := vm.errorObj(id); o != nil {
			if o.Failure == nil {
				vm.LocateStack(id, offset, source)
			}
			return
		}
	}
	if t.Trace == "" {
		t.Trace = vm.StackTraceAt(&offset, source)
	}
}

// TakeThrown takes where e was thrown, for a promise it rejects; nil when the
// last value seen thrown is another.
func (vm *VM) TakeThrown(e Value) *Thrown {
	t := vm.LastThrown
	if t == nil || !SameValue(t.Value, e) {
		return nil
	}
	vm.LastThrown = nil
	return t
}

// RejectedAt records that promise p, made at site (nil for none), is rejected
// with e: a failure not located yet is located there. It returns where e was
// thrown.
func (vm *VM) RejectedAt(p ID, e Value, site *CallSite) *Thrown {
	// Locate an error whose failure has no site yet.
	if id, ok := e.AsObj(); ok && site != nil {
		if o := vm.errorObj(id); o != nil && o.Failure != nil && !o.Failure.HasOffset {
			if o.Failure.Host {
				vm.LocateHostFailure(id, site.Offset(), site.Source(), p)
			} else {
				o.Failure.Offset, o.Failure.HasOffset = site.Offset(), true
				o.Failure.Source = site.Source()
				vm.LocateStackSettled(id, site.Offset(), site.Source(), p)
			}
		}
	}
	if t := vm.TakeThrown(e); t != nil {
		return t
	}
	t := &Thrown{Value: e}
	if site != nil {
		t.Site, t.HasSite = *site, true
	}
	return t
}

// StackAtHandler leaves the lines of a host failure's stack to the handler
// that catches it (see StackCaught): until then they are undefined.
func (vm *VM) StackAtHandler(id ID) { vm.setStackValue(id, UndefValue()) }

// StackCaught records that a handler of frame frameIdx caught e: a host
// failure's stack not read yet names the frame's site, where the program
// observed it (none in a native frame).
func (vm *VM) StackCaught(e Value, frameIdx int) {
	// Ignore values that are not objects and frames outside the stack.
	id, ok := e.AsObj()
	if !ok || frameIdx < 0 || frameIdx >= len(vm.Frames) {
		return
	}
	o := vm.errorObj(id)
	if o == nil {
		return
	}
	i, ok := o.Find(vm.Names.Stack)
	if !ok || !o.Props[i].Flags.Has(PropPendingStack) || o.Props[i].Value.Kind != ValUndef {
		return
	}

	// The frame's site, or no line in a native frame.
	f := &vm.Frames[frameIdx]
	line := ""
	if f.Kind != FrameNative && f.Kind != FrameHost {
		if at, ok := posAt(f.Proto, max(int(f.PC)-1, 0)); ok {
			line = vm.StackLine(at, "", f.Proto.Source())
		}
	}
	text := vm.NewString(line)
	o = vm.GetObj(id)
	o.Props[i].Value = text
}

// LocateStack points the lines of a failure's stack not read yet at the site
// offset it failed at, once it has one.
func (vm *VM) LocateStack(id ID, offset, source uint32) {
	vm.LocateStackSettled(id, offset, source, NoID)
}

// LocateStackSettled is LocateStack for a host call at offset that settles
// the promise settled (see StackTraceSettled).
func (vm *VM) LocateStackSettled(id ID, offset, source uint32, settled ID) {
	// Ignore a missing object.
	o := vm.GetObj(id)
	if o == nil {
		return
	}

	// The stack slot to fill: pending, with no lines yet.
	slot, hasSlot := o.Find(vm.Names.Stack)
	if hasSlot {
		p := &o.Props[slot]
		hasSlot = p.Flags.Has(PropPendingStack) && p.Value.Kind == ValStr && vm.Text(p.Value) == ""
	}
	traced := o.Kind == KindError && o.Failure != nil && !o.Failure.HasTrace
	if !hasSlot && !traced {
		return
	}

	// Compute the trace and record it on the error.
	line := vm.StackTraceSettled(&offset, source, settled)
	o = vm.GetObj(id)
	if traced {
		o.Failure.Trace, o.Failure.HasTrace = line, true
	}
	if hasSlot {
		text := vm.NewString(line)
		o = vm.GetObj(id)
		o.Props[slot].Value = text
	}
}

// FixStack formats the stack property key of id at its first read: its
// header, the error's name and message read without running code, then its
// lines. The result is its value from then on.
func (vm *VM) FixStack(id ID, key Atom) Value {
	// Ignore a missing object.
	o := vm.GetObj(id)
	if o == nil {
		return UndefValue()
	}
	i, ok := o.Find(key)
	if !ok {
		return UndefValue()
	}

	// Undefined lines are a host failure's no handler caught.
	trace := vm.Text(o.Props[i].Value)
	text := vm.NewString(vm.ErrorToString(id) + trace)
	o = vm.GetObj(id)
	o.Props[i].Value = text
	o.Props[i].Flags &^= PropPendingStack
	return text
}

// ErrorToString formats an error's "name: message" header as display reads
// it: data properties only, so a getter reads as undefined.
func (vm *VM) ErrorToString(id ID) string {
	name, message := defaultErrorName, ""
	if v := vm.peek(id, vm.Names.Name); v.Kind != ValUndef {
		name = vm.displayText(v)
	}
	if v := vm.peek(id, vm.Names.Message); v.Kind != ValUndef {
		message = vm.displayText(v)
	}
	return errorHeader(name, message)
}

// errorHeader joins name and message as "name: message", leaving out an empty part.
func errorHeader(name, message string) string {
	switch {
	case name == "":
		return message
	case message == "":
		return name
	default:
		return name + ": " + message
	}
}

// displayText converts a primitive to text without running code.
func (vm *VM) displayText(v Value) string {
	switch v.Kind {
	case ValStr:
		return vm.Text(v)
	case ValNum:
		return FormatNumber(v.Num)
	case ValBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case ValNull:
		return "null"
	default:
		return vm.FormatValue(v)
	}
}
