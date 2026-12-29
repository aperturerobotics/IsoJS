package vm

import (
	"math"
	"slices"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// iter.go is the VM's iterator record, ported from psychoscript's open_record,
// iter_step_with and iter_close. A record lives in two adjacent local slots:
// the iterator, and the next method to call, which is undefined when the VM
// steps a built-in iterator itself. Stepping is lazy, so a loop sees the
// values its iterable produces as it runs, and a loop left early closes the
// iterator through its return method.
//
// The VM steps an iterator itself when it opens the iterable directly: a
// string, an array whose Symbol.iterator is still Array.prototype.values, a
// Map, a Set, a byte view, a generator or a built-in iterator. Any other
// value opens through its Symbol.iterator method, and a built-in iterator
// that method returned is stepped through its next method, as a program
// would.

// Iteration contexts of OpGetIter's Flags, matching compiler.IterForOf and
// its siblings, and iterSpread, which only OpArraySpread uses. Each words
// the error for a value that is not iterable.
const (
	iterForOf       uint8 = 0
	iterForAwait    uint8 = 1
	iterDestructure uint8 = 2
	iterDelegate    uint8 = 3
	iterSpread      uint8 = 4
)

// IterNextLoop in OpIterNext's Flags, matching compiler.IterNextLoop, makes
// it a for-of loop's back edge: it pushes the next value and jumps back to
// B, metered as a backward jump, or falls through once the iterator is
// done.
const IterNextLoop uint8 = 1

// RestArgs in OpRest's Flags, matching compiler.RestArgs, pushes the frame's
// extra arguments and their count, a spread argument list for OpSuperCall,
// in place of a rest array.
const RestArgs uint8 = 1

// LoadThisUndef in OpGetLocal's, OpSetLocal's or OpGetUpval's Flags, matching
// compiler.LoadThisUndef, pushes an undefined receiver after the value: a
// plain call's callee and this in one dispatch.
const LoadThisUndef uint8 = 1

// exoticExhausted marks an exotic iterator that has reported done; it stays
// done even if its target later grows, as %ArrayIteratorPrototype%.next
// requires.
const exoticExhausted = math.MaxInt

// notIterable is the error for iterating src, which is not iterable, in
// context ctx.
func (v *Vm) notIterable(src Value, ctx uint8) Value {
	switch ctx {
	case iterDestructure:
		return v.TypeError("Array destructuring requires a supported iterable value.")
	case iterDelegate:
		return v.TypeError("yield* requires a compatible iterable value.")
	case iterSpread:
		return v.TypeError("Spread requires a synchronous iterable.")
	case iterForAwait:
		return v.InvalidData("for await...of requires an iterable value, received " + v.DescribeValue(src) + ".")
	default:
		return v.InvalidData("for...of requires an iterable value, received " + v.DescribeValue(src) + ".")
	}
}

// newListIter returns a built-in iterator over items, which nothing else
// holds: an exotic iterator over a private array.
func (v *Vm) newListIter(items []Value) Value {
	arr := v.NewArray(items)
	return v.NewExoticIter(arr.Obj(), IterValues)
}

// StringIter returns an iterator over string s's code points, as
// String.prototype[Symbol.iterator] gives it; its tag is String Iterator.
func (v *Vm) StringIter(s Value) Value {
	it := v.newListIter(v.codePoints(s))
	v.Heap.Get(it.Obj()).Exotic().Str = true
	return it
}

// newMapIter returns a built-in iterator over Map or Set id's entries.
func (v *Vm) newMapIter(id Id, kind IterKind) Value {
	// A loop makes one per pass, so its state comes from a shared block.
	it, obj := v.newObject(v.Realm.IterProto, ObjMapIter)
	state := &v.Heap.mapIterSlab.carve(1)[:1][0]
	state.Target, state.Kind = id, kind
	obj.SetMapIter(state)
	return ObjValue(it)
}

// arrayWalked reports whether the VM may step array id itself: the
// protector holds (see arraysWalked) and its Symbol.iterator is still
// Array.prototype.values, or, in a realm without
// the array builtins, absent. It runs no code: a Symbol.iterator getter on
// the array or its chain answers false and runs once, in openIter.
func (v *Vm) arrayWalked(id Id) bool {
	// Read the array's iterator method once the protector holds.
	if !v.arraysWalked() {
		return false
	}

	// An array on Array.prototype with no Symbol.iterator of its own reads
	// the slot arraysWalked just found holding Array.prototype.values, so
	// it needs no chain lookup.
	if obj := v.Heap.Get(id); obj.Proto == v.Realm.ArrayProto && v.Realm.ArrayValues != NoID {
		if _, own := obj.Props.Get(SymIterator); !own {
			return true
		}
	}

	// Find the method along the chain as getProp would, but never run a
	// getter: a caller that gets false opens the iterator through openIter,
	// which reads Symbol.iterator itself, and the language reads it once.
	m := UndefValue()
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); {
		obj := v.Heap.Get(cur)
		if p, ok := obj.Props.Get(SymIterator); ok {
			if p.IsAccessor() {
				return false
			}
			m = p.Value
			break
		}
		cur = obj.Proto
	}
	if v.Realm.ArrayValues == NoID {
		// A realm without the array builtins has no values function to
		// compare with; an array with no iterator method of its own is walked.
		return m.Kind == KindUndef
	}
	return m.Kind == KindObj && m.Obj() == v.Realm.ArrayValues
}

// walks reports whether the VM iterates src itself, as psychoscript's walks:
// a string, a walked array, a byte view, a Map, a Set or a built-in iterator.
func (v *Vm) walks(src Value) bool {
	// Strings walk; of objects, only the kinds the VM steps itself.
	if src.Kind == KindStr {
		return true
	}
	if src.Kind != KindObj {
		return false
	}
	switch v.Heap.Get(src.Obj()).Kind {
	case ObjArray:
		return v.arrayWalked(src.Obj())
	case ObjExoticIter:
		return v.hostIter(src.Obj()) || v.arraysWalked()
	case ObjBytes, ObjArguments:
		return v.arraysWalked()
	case ObjMap, ObjSet, ObjMapIter:
		return true
	}
	return false
}

// hostIter reports whether id is an exotic iterator over a byte view or a
// host source such as URLSearchParams or Headers: psychoscript's ExoticIter,
// as against its ArrayIter, StrIter and ListIter, which are exotic iterators
// over an array here. psychoscript always walks one as a source, yet steps
// it by reading its next each step and closes it through its return.
func (v *Vm) hostIter(id Id) bool {
	ed := v.Heap.Get(id).Exotic()
	return ed != nil && !ed.Str && v.Heap.Get(ed.Target).Kind != ObjArray
}

// walkState is the array-iteration protector's state. It starts at
// walkUnknown, moves once to walkSlow or walkExact, and from either to
// walkCleared, where it stays.
type walkState uint8

const (
	// walkUnknown is the state before arraysWalked first reads the slots.
	walkUnknown walkState = iota
	// walkSlow holds the slots' originals where a slot is not an own data
	// property of its prototype, so a write elsewhere on the chain can
	// change what it reads; arraysWalked reads both slots on every call.
	walkSlow
	// walkExact holds the originals as own data properties of the two
	// prototypes, which carry FlagProtector. Every write of an own
	// property of either then reaches guard: setProp, deleteObjProp and
	// DefineOwnProperty call it, defineOwn and the accessor defines send
	// the state back to walkUnknown (rewalk), and the inline cache writes in
	// execSetProp and ownWriteIC skip a flagged object. So the slots hold
	// their originals for as long as the state stays exact, and
	// arraysWalked answers without reading them.
	walkExact
	// walkCleared is psychoscript's cleared protector: a slot was written
	// or found changed, and arrays are not walked again.
	walkCleared
)

// arraysWalked is psychoscript's array-iteration protector: whether
// Array.prototype[Symbol.iterator] is still Array.prototype.values and the
// built-in iterators' next still the VM's own, so the VM steps arrays, byte
// views, arguments objects and their iterators itself.
//
// The reference clears a one-way flag on any write of either slot (guard).
// While exact, so does this; otherwise walkSlots reads the slots.
func (v *Vm) arraysWalked() bool {
	if v.walk == walkExact && !checkWalk {
		return true
	}
	return v.walkSlots()
}

// walkSlots reads the protector's slots for arraysWalked. It clears the
// protector whenever it finds a slot changed, which covers a write that
// guard does not see while the state is walkSlow; a program that writes
// the original back that way before any iteration still walks. The first
// read makes the state exact when both slots are own data properties.
func (v *Vm) walkSlots() bool {
	// Once cleared, the protector stays cleared.
	if v.walk == walkCleared {
		return false
	}

	// Each slot must hold its original, where the realm installed one.
	r := &v.Realm
	if r.ArrayValues != NoID {
		m := v.protoSlot(r.ArrayProto, SymIterator, &v.walkAt[0])
		if m.Kind != KindObj || m.Obj() != r.ArrayValues {
			if v.walk == walkExact {
				panic("isojs: exact array protector missed a write of Array.prototype[Symbol.iterator]")
			}
			v.walk = walkCleared
			return false
		}
	}
	if r.IterNext != NoID {
		m := v.protoSlot(r.IterProto, v.Names.Next, &v.walkAt[1])
		if m.Kind != KindObj || m.Obj() != r.IterNext {
			if v.walk == walkExact {
				panic("isojs: exact array protector missed a write of the iterators' next")
			}
			v.walk = walkCleared
			return false
		}
	}

	// On the first read, own data slots make the protector exact.
	if v.walk == walkUnknown {
		v.walk = walkSlow
		if v.ownOriginal(r.ArrayProto, SymIterator, r.ArrayValues) && v.ownOriginal(r.IterProto, v.Names.Next, r.IterNext) {
			v.Heap.Get(r.ArrayProto).Flags |= FlagProtector
			v.Heap.Get(r.IterProto).Flags |= FlagProtector
			v.walk = walkExact
		}
	}
	return true
}

// ownOriginal reports whether key is an own data property of proto holding
// the function want, or want is NoID, a slot the realm left empty.
func (v *Vm) ownOriginal(proto Id, key Atom, want Id) bool {
	if want == NoID {
		return true
	}
	p, ok := v.Heap.Get(proto).Props.Get(key)
	return ok && !p.IsAccessor() && p.Value.Kind == KindObj && p.Value.Obj() == want
}

// protoSlot returns what peek(id, key) returns, reading an own property of
// id at the position *at remembers without a lookup when that position still
// holds key: a table holds each key once, so the key there is the own
// property, whatever was added or deleted since. Otherwise it finds the key,
// remembers its position and, when id has no own key, walks the chain as
// peek does. A changed value or an accessor in place reads as peek reads it,
// so a write an inline cache made, which neither reshapes the table nor
// reaches guard, still shows.
func (v *Vm) protoSlot(id Id, key Atom, at *int32) Value {
	// Read the remembered position, or find and remember the key's.
	pt := &v.Heap.Get(id).Props
	i := int(*at)
	if i >= len(pt.List) || pt.List[i].Key != key {
		if i = pt.Find(key); i < 0 {
			return v.peek(id, key)
		}
		*at = int32(i)
	}

	// An accessor reads as undefined, as peek has it, and runs nothing.
	if p := &pt.List[i]; !p.IsAccessor() {
		return p.Value
	}
	return UndefValue()
}

// guard is psychoscript's guard: a write of key on id that is one of the
// protector's slots clears it for the rest of the run.
func (v *Vm) guard(id Id, key Atom) {
	if v.protectorSlot(id, key) {
		v.walk = walkCleared
	}
}

// rewalk sends an exact protector back to walkUnknown when key on id is one
// of its slots, for a define that psychoscript's guard does not see: the
// next arraysWalked reads the slots after the define, and clears the
// protector only if the value changed, as walkSlow would find it.
func (v *Vm) rewalk(id Id, key Atom) {
	if v.walk == walkExact && v.protectorSlot(id, key) {
		v.walk = walkUnknown
	}
}

// protectorSlot reports whether key on id is one of the two slots
// arraysWalked reads.
func (v *Vm) protectorSlot(id Id, key Atom) bool {
	r := &v.Realm
	return key == SymIterator && id == r.ArrayProto || key == v.Names.Next && id == r.IterProto
}

// accessorOn reports whether key resolves to an accessor on id's chain.
func (v *Vm) accessorOn(id Id, key Atom) bool {
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); cur = v.Heap.Get(cur).Proto {
		if p, ok := v.Heap.Get(cur).Props.Get(key); ok {
			return p.IsAccessor()
		}
	}
	return false
}

// openFuel is psychoscript's open_fuel: what opening src in context ctx
// costs once its iterator is got. A value the VM walks costs nothing, but
// under yield*; a Symbol.iterator method the program wrote costs its own
// frame, and a native one fifty.
func (v *Vm) openFuel(src Value, ctx uint8) int32 {
	// Walked values and program methods add nothing.
	if src.Kind != KindObj || v.walks(src) && ctx != iterDelegate {
		return 0
	}
	m := v.peek(src.Obj(), SymIterator)
	if v.accessorOn(src.Obj(), SymIterator) || m.Kind == KindObj && v.Heap.Get(m.Obj()).Kind == ObjClosure {
		return 0
	}
	return NativeFuel
}

// closeFuel is psychoscript's close_fuel: what closing it early costs, the
// call of a generator's, an iterator helper's or a native return method.
func (v *Vm) closeFuel(it Value) int32 {
	// Only those whose return is native cost its call.
	if it.Kind != KindObj {
		return 0
	}
	switch obj := v.Heap.Get(it.Obj()); obj.Kind {
	case ObjGenerator, ObjIterHelper:
		return NativeFuel
	case ObjOrdinary:
		m := v.peek(it.Obj(), v.Names.Return)
		if m.Kind == KindObj && v.Heap.Get(m.Obj()).Kind == ObjNative {
			return NativeFuel
		}
	}
	return 0
}

// CloseFuel is closeFuel for a built-in that closes an iterator as a
// psychoscript prelude loop does, spending it once the close succeeds.
func (v *Vm) CloseFuel(it Value) int32 {
	return v.closeFuel(it)
}

// openIter opens an iterator record over src in context ctx: the iterator
// and the next method to call, undefined when the VM steps the iterator
// itself.
func (v *Vm) openIter(src Value, ctx uint8) (it, next Value, errVal *Value) {
	return v.openIterAs(src, ctx, true)
}

// openIterAs is openIter, where getterMethod is whether a getter's nullish
// Symbol.iterator fails as no method (psychoscript's open frame) rather
// than as no iterable (the async-from-sync fallback's check).
func (v *Vm) openIterAs(src Value, ctx uint8, getterMethod bool) (it, next Value, errVal *Value) {
	// Open the iterator, then spend what psychoscript's open costs.
	cost := v.openFuel(src, ctx)
	it, next, errVal = v.openRecord(src, ctx, getterMethod)
	if errVal == nil {
		v.spend(cost)
	}
	return it, next, errVal
}

// iterNoCheck is the ctx openRecord uses once a getter's result is
// checked only as a method.
const iterNoCheck uint8 = 0xff

// callsProgram is psychoscript's calls_program: whether f is a callable
// the program wrote, not a native function.
func (v *Vm) callsProgram(f Value) bool {
	return v.IsCallable(f) && v.Heap.Get(f.Obj()).Kind != ObjNative
}

// openRecord is openIter before its fuel.
func (v *Vm) openRecord(src Value, ctx uint8, getterMethod bool) (it, next Value, errVal *Value) {
	// Open the values the VM walks itself.
	switch src.Kind {
	case KindStr:
		return v.newListIter(v.codePoints(src)), UndefValue(), nil
	case KindObj:
		obj := v.Heap.Get(src.Obj())
		switch obj.Kind {
		case ObjArray:
			if v.arrayWalked(src.Obj()) {
				return v.NewExoticIter(src.Obj(), IterValues), UndefValue(), nil
			}
		case ObjMap:
			return v.newMapIter(src.Obj(), IterEntries), UndefValue(), nil
		case ObjSet:
			return v.newMapIter(src.Obj(), IterValues), UndefValue(), nil
		case ObjMapIter, ObjGenerator:
			return src, UndefValue(), nil
		case ObjExoticIter:
			// An array's is stepped by the VM only while the protector
			// holds; after, its next is read once and called each step. A
			// host one opens through its Symbol.iterator below.
			if v.hostIter(src.Obj()) {
				break
			}
			if v.arraysWalked() {
				return src, UndefValue(), nil
			}
			return v.keepNext(src)
		case ObjArguments:
			// Walked, as psychoscript's get_iterator walks it: the values of
			// its enumerable own keys when iteration starts.
			if v.arraysWalked() {
				return v.newListIter(v.argumentsEntries(src.Obj())), UndefValue(), nil
			}
		}
	default:
		e := v.notIterable(src, ctx)
		return UndefValue(), UndefValue(), &e
	}

	// Call any other object's Symbol.iterator method. A getter's result
	// is checked only as a method, as psychoscript's open frame checks it.
	byGetter := v.accessorOn(src.Obj(), SymIterator)
	r := v.getProp(src.Obj(), SymIterator, src)
	if r.IsErr {
		return UndefValue(), UndefValue(), valueRef(r.Err)
	}
	if byGetter && getterMethod {
		ctx = iterNoCheck
	}

	// The async-from-sync fallback takes a getter's program method as it
	// is; anything else it reads again, as psychoscript's get_iterator
	// does, which fails a nullish method as a for...of.
	if byGetter && !getterMethod && !v.callsProgram(r.Value) {
		if r = v.getProp(src.Obj(), SymIterator, src); r.IsErr {
			return UndefValue(), UndefValue(), valueRef(r.Err)
		}
		ctx = iterForOf
	}
	if ctx != iterNoCheck && (r.Value.Kind == KindUndef || r.Value.Kind == KindNull) {
		e := v.notIterable(src, ctx)
		return UndefValue(), UndefValue(), &e
	}
	if !v.IsCallable(r.Value) {
		e := v.TypeError("Iterator method must be a function.")
		return UndefValue(), UndefValue(), &e
	}
	res := v.Call(r.Value, src, nil)
	if res.IsErr {
		return UndefValue(), UndefValue(), valueRef(res.Err)
	}
	it = res.Value
	if it.Kind != KindObj {
		e := v.TypeError("Iterator method result must be an object.")
		return UndefValue(), UndefValue(), &e
	}

	// Read and check next, as psychoscript's open_with does for any
	// method it calls. Then a generator steps itself, and so does a
	// built-in iterator the method returned for a value the VM walks, such
	// as a byte view's; any other iterator keeps the next it read.
	it, next, errVal = v.keepNext(it)
	if errVal != nil {
		return it, next, errVal
	}
	switch v.Heap.Get(it.Obj()).Kind {
	case ObjGenerator:
		return it, UndefValue(), nil
	case ObjExoticIter, ObjMapIter:
		if v.walks(src) {
			return it, UndefValue(), nil
		}
	}
	return it, next, nil
}

// keepNext is the iterator record over it that reads its next method once
// and calls it each step.
func (v *Vm) keepNext(it Value) (Value, Value, *Value) {
	nr := v.getProp(it.Obj(), v.Names.Next, it)
	if nr.IsErr {
		return UndefValue(), UndefValue(), valueRef(nr.Err)
	}
	if !v.IsCallable(nr.Value) {
		e := v.TypeError("Iterator next must be a function.")
		return UndefValue(), UndefValue(), &e
	}
	return it, nr.Value, nil
}

// codePoints splits string s into its code points; a lone surrogate is its
// own step.
func (v *Vm) codePoints(s Value) []Value {
	// Split a string with no unpaired surrogates by rune.
	text := v.Text(s.Str())
	out := make([]Value, 0, v.Atoms.UnitCount(s.Str()))
	if !HasMark(text) {
		var buf [utf8.UTFMax]byte
		for _, r := range text {
			if r < utf8.RuneSelf {
				out = append(out, v.CharStr(uint16(r)))
				continue
			}
			out = append(out, v.BytesVal(utf8.AppendRune(buf[:0], r)))
		}
		return out
	}

	// Otherwise walk its UTF-16 units, joining each surrogate pair.
	units := UnitsOf(text)
	for i := 0; i < len(units); i++ {
		n := 1
		if utf16.IsSurrogate(rune(units[i])) && i+1 < len(units) && units[i] < 0xDC00 && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
			n = 2
		}
		out = append(out, v.StrVal(StringFromUnits(units[i:i+n])))
		i += n - 1
	}
	return out
}

// iterStep advances the record (it, next): the next value, or ok false once
// the iterator is done.
func (v *Vm) iterStep(it, next Value) (val Value, ok bool, errVal *Value) {
	return v.iterStepAs(it, next, false)
}

// iterStepAs is iterStep, collecting for a spread or rest: psychoscript runs
// a generator those collect on in its frame, so a resume at a yield* spends
// no back-edge.
func (v *Vm) iterStepAs(it, next Value, collect bool) (val Value, ok bool, errVal *Value) {
	// A cleared record is done.
	if it.Kind != KindObj {
		return UndefValue(), false, nil
	}

	// Step the iterators the VM runs itself.
	if next.Kind == KindUndef {
		obj := v.Heap.Get(it.Obj())
		switch obj.Kind {
		case ObjExoticIter:
			if !v.hostIter(it.Obj()) {
				val, ok = v.StepExoticIter(it.Obj())
				return val, ok, nil
			}
			return v.stepHostIter(it)
		case ObjMapIter:
			val, ok = v.stepMapIter(obj)
			return val, ok, nil
		case ObjGenerator:
			val, done, thrown := v.resumeGenerator(it.Obj(), 0, UndefValue(), !collect)
			if thrown != nil {
				return UndefValue(), false, thrown
			}

			// A finished generator's return value is not an element, as
			// resultParts drops a done result's value.
			if done {
				return UndefValue(), false, nil
			}
			return val, true, nil
		}
		nr := v.getProp(it.Obj(), v.Names.Next, it)
		if nr.IsErr {
			return UndefValue(), false, valueRef(nr.Err)
		}
		next = nr.Value
	}

	// Call next as bytecode calls it, counted, but an iterator helper's, then
	// read the result's done and value.
	var res Res
	if v.Heap.Get(it.Obj()).Kind == ObjIterHelper {
		res = v.Call(next, it, nil)
	} else {
		res = v.CallCounted(next, it, nil)
	}
	if res.IsErr {
		return UndefValue(), false, valueRef(res.Err)
	}
	return v.resultParts(res.Value)
}

// nextLoopStep starts the step of the for-of back edge over the record at
// stack position at when the record's next is a plain closure, pushing its
// frame on the iterator as a FrameKindLoopNext frame of the running loop,
// and reports whether it did. iterStep's CallCounted would run the same
// frame to completion in a nested Run; the frame's return reaches
// loopNextDone instead. It declines, leaving the step to iterStep, when
// pushing the frame would tick or pass the depth limit, so a budget, an
// interrupt or a limit is met where the call would meet it, and the
// caller's back edge charge leaves the budget above zero.
func (v *Vm) nextLoopStep(at int) bool {
	// Only a plain closure next, with steps to spare and depth below the
	// limit.
	rec, next := v.Stack[at], v.Stack[at+1]
	if rec.Kind != KindObj || next.Kind != KindObj || v.budget <= 2 || v.interrupted.Load() || v.progDepth() > MaxDepth {
		return false
	}
	id, ok := v.plainClosure(next.Obj())
	if !ok {
		return false
	}

	// Lay out the call as [next, iterator] with no arguments and push its
	// frame, which cannot fail past the checks above.
	fpos := len(v.Stack)
	v.push(next)
	v.push(rec)
	v.pushClosureFrame(id, fpos, 0, false, false)
	v.Frames[len(v.Frames)-1].Kind.Tag = FrameKindLoopNext
	return true
}

// loopNextDone finishes the step a FrameKindLoopNext frame took once the
// frame has returned its result to the stack top: it reads the result as
// iterStep does, then pushes the value and enters the loop's body, or at
// the end clears the record and falls through, or on failure clears it and
// throws at the loop, as execIterLoop does.
func (v *Vm) loopNextDone() execStatus {
	// Read the result, then find the loop's record.
	val, ok, errVal := v.resultParts(v.pop())
	f, op := v.loopOp()
	at := iterSlots(f, op.A)

	// Enter the body with the value, or clear the record.
	if errVal != nil {
		v.Stack[at] = UndefValue()
		return v.throwOp(*errVal)
	}
	if !ok {
		v.Stack[at] = UndefValue()
		return execContinue
	}
	v.push(val)
	f.PC = int(op.B)
	return execContinue
}

// resultParts reads iterator result r: its value, or ok false when it is
// done, reading done and then value through any getters.
func (v *Vm) resultParts(r Value) (Value, bool, *Value) {
	// A result must be an object; read done, then value, through any
	// getters.
	if r.Kind != KindObj {
		e := v.TypeError("Iterator next() result must be an object.")
		return UndefValue(), false, &e
	}
	d := v.getCalling(r.Obj(), v.Names.Done, r)
	if d.IsErr {
		return UndefValue(), false, valueRef(d.Err)
	}
	if v.truthy(d.Value) {
		return UndefValue(), false, nil
	}
	val := v.getCalling(r.Obj(), v.Names.Value, r)
	if val.IsErr {
		return UndefValue(), false, valueRef(val.Err)
	}
	return val.Value, true, nil
}

// stepHostIter steps host iterator it, whose record keeps no next, as
// psychoscript's call_next steps its ExoticIter: next is read again each
// step and called uncounted. While next is still the VM's own, the step is
// the VM's, which is what calling it would do.
func (v *Vm) stepHostIter(it Value) (Value, bool, *Value) {
	// Read next again, stepping directly while it is the VM's own, and
	// otherwise call it as a native frame does, uncounted.
	nr := v.getProp(it.Obj(), v.Names.Next, it)
	if nr.IsErr {
		return UndefValue(), false, valueRef(nr.Err)
	}
	if nr.Value.Kind == KindObj && nr.Value.Obj() == v.Realm.IterNext {
		val, ok := v.StepExoticIter(it.Obj())
		return val, ok, nil
	}
	res := v.Call(nr.Value, it, nil)
	if res.IsErr {
		return UndefValue(), false, valueRef(res.Err)
	}
	return v.resultParts(res.Value)
}

// IterStep is iterStep for a built-in that consumes an iterator record as
// a psychoscript prelude loop does: the next value, or ok false once done.
func (v *Vm) IterStep(it, next Value) (Value, bool, *Value) {
	return v.iterStep(it, next)
}

// iterClose closes iterator it, which a loop or pattern left before it was
// done: a suspended generator returns, a built-in iterator needs nothing,
// and any other iterator's return method is called.
func (v *Vm) iterClose(it Value) *Value {
	// Close it, then spend what psychoscript's close costs, thrown or not.
	cost := v.closeFuel(it)
	errVal := v.closeRecord(it)
	v.spend(cost)
	return errVal
}

// closeRecord is iterClose before its fuel.
func (v *Vm) closeRecord(it Value) *Value {
	// A cleared record has nothing to close.
	if it.Kind != KindObj {
		return nil
	}

	// Return a suspended generator; built-in iterators need nothing.
	if own, errVal := v.closeOwn(it.Obj()); own {
		return errVal
	}

	// Call any other iterator's return method and check its result.
	r := v.getProp(it.Obj(), v.Names.Return, it)
	if r.IsErr {
		return valueRef(r.Err)
	}
	if r.Value.Kind == KindUndef || r.Value.Kind == KindNull {
		return nil
	}
	if !v.IsCallable(r.Value) {
		e := v.TypeError("Iterator return must be a function.")
		return &e
	}
	res := v.Call(r.Value, it, nil)
	if res.IsErr {
		return valueRef(res.Err)
	}
	if res.Value.Kind != KindObj {
		e := v.TypeError("Iterator return() result must be an object.")
		return &e
	}
	return nil
}

// closeOwn closes the iterator id as psychoscript's close does for the
// iterators the VM steps itself, without reading its return: a suspended
// generator returns, and a finished or running generator or a built-in
// iterator needs nothing. own is false for any other iterator, whose
// return method the caller reads and calls.
func (v *Vm) closeOwn(id Id) (own bool, errVal *Value) {
	obj := v.Heap.Get(id)
	switch obj.Kind {
	case ObjGenerator:
		if obj.Gen() != nil && obj.Gen().Status == GenSuspended && obj.Gen().Saved != nil {
			_, _, thrown := v.ResumeGenerator(id, 1, UndefValue())
			return true, thrown
		}
		return true, nil
	case ObjExoticIter:
		return !v.hostIter(id), nil
	case ObjMapIter:
		return true, nil
	}
	return false, nil
}

// CloseOwn is closeOwn for a built-in that closes an iterator record, with
// what the generator's return threw as an error.
func (v *Vm) CloseOwn(it Value) (own bool, err error) {
	if it.Kind != KindObj {
		return false, nil
	}
	own, errVal := v.closeOwn(it.Obj())
	if errVal != nil {
		return true, v.Throw(*errVal)
	}
	return own, nil
}

// iterSlots returns the stack index of the iterator record in local slot of
// frame f; the next method is in the slot after it.
func iterSlots(f *Frame, slot uint32) int {
	return f.Base + 2 + int(slot)
}

// iterRest steps the record in slot to its end, collecting the values. A
// generator suspended when the rest starts stays in the slot, finished, as
// psychoscript's collecting run leaves it, so the pattern's close still
// spends a generator close's fuel.
func (v *Vm) iterRest(f *Frame, slot uint32) ([]Value, *Value) {
	// Note whether the record holds a suspended generator.
	at := iterSlots(f, slot)
	it := v.Stack[at]
	keep := it.Kind == KindObj && v.Heap.Get(it.Obj()).Kind == ObjGenerator &&
		v.Heap.Get(it.Obj()).Gen() != nil && v.Heap.Get(it.Obj()).Gen().Status == GenSuspended
	end := UndefValue()
	if keep {
		end = it
	}

	// Collect to the end. Only a generator's rest is capped; psychoscript
	// collects any other iterator's without a bound.
	var items []Value
	var errVal *Value
	if v.collectsGenerator(v.Stack[at], v.Stack[at+1]) {
		items, errVal = v.genCollect(v.Stack[at].Obj(), 0)
	} else if v.arrayRecord(at) {
		// The array usually ends where it does now, so the rest's length is
		// known; a sparse one's steps grow the list past it.
		items = v.Heap.literalItems(max(0, len(v.Heap.Get(it.Obj()).Items)-int(v.Stack[at+1].Num)))
		for {
			val, ok := v.stepArrayRecord(at)
			if !ok {
				break
			}
			items = append(items, val)
		}
	} else {
		for {
			val, ok, stepErr := v.iterStepAs(v.Stack[at], v.Stack[at+1], true)
			if stepErr != nil || !ok {
				errVal = stepErr
				break
			}
			items = append(items, val)
		}
	}
	v.Stack[at] = end
	if errVal != nil {
		return nil, errVal
	}
	return items, nil
}

// collectsGenerator reports whether the record (it, next) is a generator the
// VM steps itself, which a spread or rest collects with genCollect.
func (v *Vm) collectsGenerator(it, next Value) bool {
	return it.Kind == KindObj && next.Kind == KindUndef && v.Heap.Get(it.Obj()).Kind == ObjGenerator
}

// spreadsByCall is psychoscript's spread_by_call test: whether a spread of
// src runs in its spread frame rather than inline. A source the VM walks or
// a generator spreads inline; any other runs in the frame when its
// Symbol.iterator is not native, it is stepped by call, or it is ordinary.
// The read calls no program getter: one counts as a method that is not
// native. The frame collects into a list of its own, steps even a generator
// the method returns from outside it, and appends to the literal with no
// further length check.
func (v *Vm) spreadsByCall(src Value) bool {
	// A walked source or a generator spreads inline.
	if src.Kind != KindObj || v.walks(src) {
		return false
	}
	id := src.Obj()
	kind := v.Heap.Get(id).Kind
	if kind == ObjGenerator {
		return false
	}

	// Any other runs in the frame unless a native method opens it inline.
	if kind == ObjOrdinary || kind == ObjIterHelper || (kind == ObjExoticIter && v.hostIter(id)) {
		return true
	}
	if v.ProgramGetter(id, SymIterator) {
		return true
	}
	m := v.getObjProp(id, SymIterator)
	return m.Kind != KindObj || v.Heap.Get(m.Obj()).Kind != ObjNative
}

// SizeHint returns how many values walking src will likely produce, read
// without running code: a Map's or Set's live entries, an iterator over one
// that has not stepped yet, or an array's stored items; 0 for anything else.
// Callers use it only as a slice capacity, so a source the walk changes
// costs at most a regrow, and it never exceeds the array cap.
func (v *Vm) SizeHint(src Value) int {
	// Only objects the VM steps itself have a size it can read.
	if src.Kind != KindObj {
		return 0
	}
	obj := v.Heap.Get(src.Obj())

	// Read the count the source keeps.
	n := 0
	switch obj.Kind {
	case ObjMap, ObjSet:
		if t := obj.Table(); t != nil {
			n = t.Live
		}
	case ObjMapIter:
		it := obj.MapIter()
		if it != nil && it.Target != NoID && it.Pos == 0 {
			if t := v.Heap.Get(it.Target).Table(); t != nil {
				n = t.Live
			}
		}
	case ObjArray:
		n = len(obj.Items)
	}
	return min(n, v.caps.arrayLen)
}

// iterCollect steps the record (it, next) to its end for a spread. A
// generator the spread source is itself goes through genCollect with the
// have items its target holds; any other iterator collects into a list of
// its own, and the step that would make it longer than the array cap throws
// without closing it.
func (v *Vm) iterCollect(it, next Value, have int, byCall bool) ([]Value, *Value) {
	// A generator spread inline collects through its own resumes.
	if !byCall && v.collectsGenerator(it, next) {
		return v.genCollect(it.Obj(), have)
	}

	// Size the list from a built in Map or Set iterator, which the spread
	// opened over its source and steps without running code.
	var items []Value
	if next.IsUndef() {
		if n := v.SizeHint(it); n > 0 {
			items = v.Heap.literalItems(n)
		}
	}

	// A Map or Set iterator yielding keys or values runs no code to the
	// end, so it drains in one pass over its table.
	if next.IsUndef() && it.Kind == KindObj {
		var full, drained bool
		items, full, drained = v.drainMapIter(v.Heap.Get(it.Obj()), items, v.caps.arrayLen)
		if full {
			e := v.RangeError("Invalid array length")
			return nil, &e
		}
		if drained {
			return items, nil
		}
	}

	// Step any other iterator one value at a time.
	for {
		val, ok, errVal := v.iterStepAs(it, next, true)
		if errVal != nil {
			return nil, errVal
		}
		if !ok {
			return items, nil
		}
		if len(items) >= v.caps.arrayLen {
			e := v.RangeError("Invalid array length")
			return nil, &e
		}
		items = append(items, val)
	}
}

// genCollect runs generator g to its end for a spread or rest whose target
// already holds have items. psychoscript runs such a generator in its frame,
// pushing each yield onto the target, and a yield that would pass the array
// cap throws "Invalid array length." at that yield, inside the generator:
// its handlers see it, and one that catches it and yields again meets the
// same error, while one that returns ends the collection normally. Each
// resume is a nested run that spends no yield* back-edge.
func (v *Vm) genCollect(g Id, have int) ([]Value, *Value) {
	var items []Value
	mode, arg := uint8(0), UndefValue()
	for {
		val, done, thrown := v.resumeGenerator(g, mode, arg, false)
		if thrown != nil {
			return nil, thrown
		}
		if done {
			return items, nil
		}
		if have+len(items) >= v.caps.arrayLen {
			mode, arg = 2, v.RangeError("Invalid array length.")
			continue
		}
		mode, arg = 0, UndefValue()
		items = append(items, val)
	}
}

// enumCache pairs a shape with the own enumerable string keys an ordinary
// object of that shape lists, in for-in order. Shape zero names nothing.
type enumCache struct {
	shape uint32
	keys  []Value
}

// forInKeys lists the keys a for-in loop over src visits: the enumerable
// string keys of src and its prototypes, each once, where an own key shadows
// the same key further up the chain, enumerable or not. The list may be
// shared with earlier for-in records (see Vm.enumKeys), so callers only
// read it. It fails only when the run ends during a long list.
func (v *Vm) forInKeys(src Value) ([]Value, error) {
	// A string lists its indexes; any other primitive lists nothing.
	switch src.Kind {
	case KindObj:
	case KindStr:
		keys := make([]Value, 0, UnitLen(v.Atoms.Get(src.Str())))
		for i := range cap(keys) {
			if err := v.BudgetPoint(i, 1023); err != nil {
				return nil, err
			}
			keys = append(keys, v.StrVal(strconv.Itoa(i)))
		}
		return keys, nil
	default:
		return nil, nil
	}

	// A chain of prototypes that lists nothing leaves only the source's own
	// keys, which are unique, so nothing needs a visited set.
	id := src.Obj()
	obj := v.Heap.Get(id)
	if !v.chainUnlisted(obj.Proto) {
		return v.forInChainKeys(id)
	}

	// An ordinary object's nonzero shape fixes its own enumerable keys, so
	// a source of the shape last listed shares that list.
	s := obj.Props.Shape
	if s == 0 || obj.Kind != ObjOrdinary {
		return v.ownEnumKeys(id)
	}
	if s != v.enumKeys.shape {
		keys, err := v.ownEnumKeys(id)
		if err != nil {
			return nil, err
		}
		v.enumKeys = enumCache{shape: s, keys: keys}
	}
	return v.enumKeys.keys, nil
}

// forInRecord returns the private array a for-in loop steps keys through:
// the spare a finished loop left, refilled, or a new array.
func (v *Vm) forInRecord(keys []Value) Value {
	// Take the spare, charging and marking the keys as newArray does.
	if id := v.forInSpare; id != NoID {
		v.forInSpare = NoID
		v.chargeHeap(elementBytes * uint64(len(keys)))
		v.markContainedAll(keys)
		v.Heap.Get(id).Items = keys
		return ObjValue(id)
	}

	// Otherwise mark a new array as a record, so its loop's end can spare it.
	id := v.newArray(keys)
	v.Heap.Get(id).Flags |= FlagForInRecord
	return ObjValue(id)
}

// forInChainKeys lists the for-in keys of object id along a prototype chain
// that lists keys of its own: a key a nearer object holds, listed or not,
// hides the same key further along the chain.
func (v *Vm) forInChainKeys(id Id) ([]Value, error) {
	// The first keys met are kept in an array, which moves to a map once it
	// fills.
	var keys []Value
	var few, own [16]Atom
	seen, atoms := few[:0], own[:0]
	var visited map[Atom]bool
	for cur := id; cur != NoID; cur = v.Heap.Get(cur).Proto {
		var err error
		if atoms, err = v.appendOwnKeys(atoms[:0], cur, true); err != nil {
			return nil, err
		}
		for i, k := range atoms {
			if err := v.BudgetPoint(i, 1023); err != nil {
				return nil, err
			}
			if visited[k] || visited == nil && slices.Contains(few[:len(seen)], k) || v.IsSymbolKey(k) {
				continue
			}
			if visited != nil {
				visited[k] = true
			} else if seen = append(seen, k); len(seen) == len(few) {
				visited = make(map[Atom]bool, 2*len(few))
				for _, s := range seen {
					visited[s] = true
				}
			}
			if s, ok := v.OwnSlot(cur, k); ok && s.Enumerable {
				keys = append(keys, v.AtomVal(k))
			}
		}
	}
	return keys, nil
}

// chainUnlisted reports whether no object on the prototype chain from id
// holds a key for-in lists: each is ordinary, so its property table is its
// whole key set, and none of its properties is enumerable, as on
// Object.prototype and class prototypes. It reads each object's flags once.
func (v *Vm) chainUnlisted(id Id) bool {
	for cur := id; cur != NoID; {
		obj := v.Heap.Get(cur)
		if obj.Kind != ObjOrdinary {
			return false
		}
		for i := range obj.Props.List {
			if obj.Props.List[i].Flags&PropEnumerable != 0 {
				return false
			}
		}
		cur = obj.Proto
	}
	return true
}

// ownEnumKeys returns object id's own enumerable string keys as values, in
// property key order. An ordinary object's flags answer without a slot
// lookup per key; any other kind asks OwnSlot.
func (v *Vm) ownEnumKeys(id Id) ([]Value, error) {
	// An ordinary object without index keys lists its enumerable string
	// keys in table order, which is their insertion order, in one pass.
	obj := v.Heap.Get(id)
	if obj.Kind == ObjOrdinary {
		keys := make([]Value, 0, len(obj.Props.List))
		for i := range obj.Props.List {
			p := &obj.Props.List[i]
			if p.Flags&PropEnumerable == 0 || v.Atoms.IsSymbol(p.Key) {
				continue
			}
			if _, ok := v.Atoms.AtomIndex(p.Key); ok {
				return v.sortedEnumKeys(id), nil
			}
			keys = append(keys, v.AtomVal(p.Key))
		}
		return keys, nil
	}

	// Any other kind reports each key's enumerability through its slot.
	var keys []Value
	atoms, err := v.appendOwnKeys(nil, id, true)
	if err != nil {
		return nil, err
	}
	for i, k := range atoms {
		if err := v.BudgetPoint(i, 1023); err != nil {
			return nil, err
		}
		if v.IsSymbolKey(k) {
			continue
		}
		if s, ok := v.OwnSlot(id, k); ok && s.Enumerable {
			keys = append(keys, v.AtomVal(k))
		}
	}
	return keys, nil
}

// sortedEnumKeys returns ordinary object id's own enumerable string keys as
// values in property key order, index keys first in ascending order, as
// appendOwnKeys sorts them.
func (v *Vm) sortedEnumKeys(id Id) []Value {
	atoms := v.ownKeys(id, false)
	keys := make([]Value, len(atoms))
	for i, k := range atoms {
		keys[i] = v.AtomVal(k)
	}
	return keys
}

// StepExoticIter advances exotic iterator id over an array or byte view: the
// next element shaped by the iterator's kind, or ok false once it is done.
func (v *Vm) StepExoticIter(id Id) (Value, bool) {
	// Find the iterator's position.
	obj := v.Heap.Get(id)
	if obj.Kind != ObjExoticIter || obj.Exotic() == nil {
		return UndefValue(), false
	}
	ed := obj.Exotic()
	idx := ed.Pos
	if idx == exoticExhausted {
		return UndefValue(), false
	}

	// Fetch target once and fast-path dense arrays before checking exotic sources.
	t := v.Heap.Get(ed.Target)
	var el Value
	if t.Kind == ObjArray {
		if idx < len(t.Items) {
			el = t.Items[idx]
			if el.Kind == KindUninit {
				el = UndefValue()
			}
			ed.Pos = idx + 1
			if ed.Kind == IterValues {
				return el, true
			}
			if ed.Kind == IterKeys {
				return NumValue(float64(idx)), true
			}
			return ObjValue(v.NewPair(NumValue(float64(idx)), el)), true
		}
		var ok bool
		if el, ok = v.arrayIterElem(ed.Target, t, idx); !ok {
			ed.Pos = exoticExhausted
			return UndefValue(), false
		}
	} else if t.Payload != nil {
		if src, ok := t.Payload.(ExoticSource); ok {
			el, ok := src.ExoticStep(v, idx, ed.Kind)
			if !ok {
				ed.Pos = exoticExhausted
				return UndefValue(), false
			}
			ed.Pos++
			return el, true
		}
		if b := iterView(t); b != nil {
			if idx >= b.Len {
				ed.Pos = exoticExhausted
				return UndefValue(), false
			}
			el = v.typedGet(ed.Target, b, idx)
		} else {
			return UndefValue(), false
		}
	} else {
		return UndefValue(), false
	}

	// Advance and shape the result by the iteration kind.
	ed.Pos++
	switch ed.Kind {
	case IterKeys:
		return NumValue(float64(idx)), true
	case IterValues:
		return el, true
	default:
		return ObjValue(v.NewPair(NumValue(float64(idx)), el)), true
	}
}

// arrayIterElem reads array t, which is id, at position idx as its values
// iterator does, reading its length at each step: a hole reads undefined,
// and ok is false at or past the length.
func (v *Vm) arrayIterElem(id Id, t *Obj, idx int) (Value, bool) {
	switch {
	case idx < len(t.Items):
		el := t.Items[idx]
		if el.Kind == KindUninit {
			el = UndefValue()
		}
		return el, true
	case t.Flags&FlagSparse != 0 && idx < v.arrayLen(t):
		// A sparse array's far element, or undefined below its length.
		return v.farElement(id, idx), true
	}
	return UndefValue(), false
}

// openArrayRecord opens the record of an array pattern over src in the
// record at stack position at without an iterator object, when src is a
// plain array the VM walks: the array sits in the iterator slot and the next
// position, as a number, in the next method's slot, which never holds a
// number otherwise. Its iterator would be a built-in values iterator, whose
// open, steps and close cost no fuel and call nothing, so stepping the array
// in place is the same walk. It reports false, opening nothing, for any
// other value.
func (v *Vm) openArrayRecord(src Value, at int) bool {
	// Only an array without a host source, walked by the VM, qualifies.
	if src.Kind != KindObj {
		return false
	}
	if obj := v.Heap.Get(src.Obj()); obj.Kind != ObjArray || obj.Data() != nil || !v.arrayWalked(src.Obj()) {
		return false
	}
	v.Stack[at], v.Stack[at+1] = src, NumValue(0)
	return true
}

// unpackArray replaces the array on top of the stack with its first n
// elements, the first on top, holes and positions past its end as
// undefined, and reports true, when the array qualifies for
// openArrayRecord and is not sparse. Stepping its record n times would
// read the same elements, call nothing and spend no fuel, and closing it
// would do nothing. A sparse array keeps the record, whose far elements
// the steps read one at a time. Any other value reports false and leaves
// the stack as it is.
func (v *Vm) unpackArray(n int) bool {
	// Only a plain dense array the VM walks qualifies.
	top := len(v.Stack) - 1
	if top < 0 || v.Stack[top].Kind != KindObj {
		return false
	}
	id := v.Stack[top].Obj()
	t := v.Heap.Get(id)
	if t.Kind != ObjArray || t.Data() != nil || t.Flags&FlagSparse != 0 || !v.arrayWalked(id) {
		return false
	}

	// Push the elements last first in place of the array.
	v.Stack = v.Stack[:top]
	for i := n - 1; i >= 0; i-- {
		el := UndefValue()
		if i < len(t.Items) && t.Items[i].Kind != KindUninit {
			el = t.Items[i]
		}
		v.Stack = append(v.Stack, el)
	}
	return true
}

// arrayRecord reports whether the record at stack position at is an open
// array record from openArrayRecord. A done record's array is cleared, as any
// finished record's iterator is.
func (v *Vm) arrayRecord(at int) bool {
	return v.Stack[at+1].Kind == KindNum && v.Stack[at].Kind == KindObj
}

// arrayRecordDone reports whether the array record at at stands past its
// array's end with no sparse tail, where stepArrayRecord reports done.
func (v *Vm) arrayRecordDone(at int) bool {
	if !v.arrayRecord(at) {
		return false
	}
	t := v.Heap.Get(v.Stack[at].Obj())
	return t.Flags&FlagSparse == 0 && int(v.Stack[at+1].Num) >= len(t.Items)
}

// stepArrayRecord steps the open array record at stack position at: the
// element at its position, advancing it, or ok false at the array's end.
func (v *Vm) stepArrayRecord(at int) (Value, bool) {
	// Read at the position and advance past it.
	id := v.Stack[at].Obj()
	el, ok := v.arrayIterElem(id, v.Heap.Get(id), int(v.Stack[at+1].Num))
	if ok {
		v.Stack[at+1].Num++
	}
	return el, ok
}

// recordStep steps the record at stack position at, an array record in
// place and any other through iterStep.
func (v *Vm) recordStep(at int) (Value, bool, *Value) {
	if v.arrayRecord(at) {
		val, ok := v.stepArrayRecord(at)
		return val, ok, nil
	}
	if v.entriesRecord(at) {
		val, ok := v.stepEntriesPair(at)
		return val, ok, nil
	}
	return v.iterStep(v.Stack[at], v.Stack[at+1])
}

// IsIterable reports whether src can be iterated, as psychoscript's
// is_iterable does: a string, a built-in collection or iterator, or an object
// whose Symbol.iterator, found along its chain, is a getter or not nullish.
// It calls no getter.
func (v *Vm) IsIterable(src Value) bool {
	// Strings and the built-in kinds iterate.
	if src.Kind == KindStr {
		return true
	}
	if src.Kind != KindObj {
		return false
	}
	switch v.Heap.Get(src.Obj()).Kind {
	case ObjArray, ObjMap, ObjSet, ObjGenerator, ObjExoticIter, ObjMapIter:
		return true
	}

	// Any other object needs a Symbol.iterator along its chain.
	for cur := src.Obj(); cur != NoID; cur = v.Heap.Get(cur).Proto {
		if p, ok := v.Heap.Get(cur).Props.Get(SymIterator); ok {
			if v.Heap.Getter(p) != nil {
				return true
			}
			return p.Value.Kind != KindUndef && p.Value.Kind != KindNull
		}
	}
	return false
}

// Flags of OpDelegateCall beside the request kind in its low two bits,
// matching compiler.DelegateAsync and compiler.DelegateNoArg.
const (
	delegateAsync uint8 = 4
	delegateNoArg uint8 = 8
)

// requestName is the iterator method a yield* request kind calls.
func requestName(kind uint8) string {
	switch kind {
	case ReqThrow:
		return "throw"
	case ReqReturn:
		return "return"
	}
	return "next"
}

// delegateDirect forwards request kind with received to an iterator the VM
// steps itself, as psychoscript's sync_delegate_step does: a generator
// resumes with the request, and a built-in iterator answers next and lacks
// throw and return. It reports the value and done flag, or missing when the
// method is absent.
func (v *Vm) delegateDirect(it Value, kind uint8, received Value) (val Value, done, missing bool, errVal *Value) {
	// A generator takes every request.
	if v.Heap.Get(it.Obj()).Kind == ObjGenerator {
		mode := uint8(0)
		switch kind {
		case ReqReturn:
			mode = 1
		case ReqThrow:
			mode = 2
		}
		// Its native throw or return costs fifty, before the body it resumes
		// runs; next was charged by the caller.
		suspended := v.Heap.Get(it.Obj()).Gen() != nil && v.Heap.Get(it.Obj()).Gen().Status == GenSuspended
		if kind != ReqNext && suspended {
			v.spend(NativeFuel)
		}
		val, done, thrown := v.ResumeGenerator(it.Obj(), mode, received)
		if kind != ReqNext && !suspended {
			v.spend(NativeFuel)
		}
		return val, done, false, thrown
	}

	// A built-in iterator answers next only.
	if kind != ReqNext {
		return UndefValue(), false, true, nil
	}
	val, ok, errVal := v.iterStep(it, UndefValue())
	return val, !ok, false, errVal
}

// enterDelegate steps generator g, the iterator of the yield* in frame f,
// with a next carrying received by entering its frame above f as
// ResumeDelegate, without the nested Run delegateDirect makes, and
// reports whether it did. Only a parked generator under a delegation
// whose OpDelegateResult follows qualifies; its yields and its return
// come back to f (yieldLoop, generatorDone) and a throw unwinds into f,
// as delegateDirect's resume hands them to the OpDelegateCall. The
// resume spends a yield*'s back edge as resumeGenerator does fromYield.
func (v *Vm) enterDelegate(f *Frame, g Id, received Value) bool {
	// Only a parked generator under a delegation result.
	obj := v.Heap.Get(g)
	if obj.Kind != ObjGenerator || f.PC >= len(f.Func.Code) || f.Func.Code[f.PC].Code != OpDelegateResult {
		return false
	}
	st := obj.Gen()
	if st == nil || st.Status != GenSuspended || st.Saved == nil || !st.Saved.Parked {
		return false
	}

	// Enter it above f; it takes the received value at its yield.
	if v.enterGenState(g, st, Resume{Tag: ResumeDelegate, Body: uint32(f.PC)}, false, true) {
		v.push(received)
	}
	return true
}

// delegateCall calls the next, throw or return method of iterator it for
// yield*, with received unless noArg, and returns the result object;
// missing reports an absent throw or return.
func (v *Vm) delegateCall(it, next Value, kind uint8, received Value, noArg bool) (r Value, missing bool, errVal *Value) {
	// Find the method: the record's next, or throw or return by name.
	m := next
	if kind != ReqNext || m.Kind == KindUndef {
		if it.Kind != KindObj {
			e := v.TypeError("Iterator " + requestName(kind) + " must be a function.")
			return UndefValue(), false, &e
		}
		mr := v.getProp(it.Obj(), v.Atoms.Intern(requestName(kind)), it)
		if mr.IsErr {
			return UndefValue(), false, valueRef(mr.Err)
		}
		m = mr.Value
		if kind != ReqNext && (m.Kind == KindUndef || m.Kind == KindNull) {
			return UndefValue(), true, nil
		}
	}
	if !v.IsCallable(m) {
		e := v.TypeError("Iterator " + requestName(kind) + " must be a function.")
		return UndefValue(), false, &e
	}

	// Call it, a native throw or return for fifty.
	if kind != ReqNext && !v.callsClosure(m) {
		v.spend(NativeFuel)
	}
	var args []Value
	if !noArg {
		args = []Value{received}
	}
	res := v.Call(m, it, args)
	if res.IsErr {
		return UndefValue(), false, valueRef(res.Err)
	}
	return res.Value, false, nil
}

// callsClosure reports whether calling f runs a closure, through any bound
// functions, which costs one unit rather than a native's fifty.
func (v *Vm) callsClosure(f Value) bool {
	for f.Kind == KindObj {
		switch obj := v.Heap.Get(f.Obj()); obj.Kind {
		case ObjClosure:
			return true
		case ObjBound:
			f = obj.Bound().Target
		default:
			return false
		}
	}
	return false
}

// iterResultParts reads the value and done flag of result r of request
// kind, which must be an object, through any getters.
func (v *Vm) iterResultParts(r Value, kind uint8) (val Value, done bool, errVal *Value) {
	// Require an object.
	if r.Kind != KindObj {
		e := v.TypeError("Iterator " + requestName(kind) + "() result must be an object.")
		return UndefValue(), false, &e
	}

	// Read done, then value.
	d := v.getCalling(r.Obj(), v.Names.Done, r)
	if d.IsErr {
		return UndefValue(), false, valueRef(d.Err)
	}
	vr := v.getCalling(r.Obj(), v.Names.Value, r)
	if vr.IsErr {
		return UndefValue(), false, valueRef(vr.Err)
	}
	return vr.Value, v.truthy(d.Value), nil
}

// iterNextFast steps the iterator record at stack slot at when it is a values
// iterator over a dense plain array, as StepExoticIter would, returning the
// element in the array's item list, or nil without side effects otherwise. The
// pointer is valid until the array's items next change. A host source, a hole,
// a sparse tail, the end and every other iterator are left to iterStep.
func (v *Vm) iterNextFast(at int) *Value {
	// An array record reads its array at its position; otherwise only a
	// fresh values iterator the VM runs itself qualifies.
	it := &v.Stack[at]
	if it.Kind != KindObj {
		return nil
	}
	if pos := &v.Stack[at+1]; pos.Kind == KindNum {
		t := v.Heap.Get(it.Obj())
		i := int(pos.Num)
		if i >= len(t.Items) || t.Items[i].Kind == KindUninit {
			return nil
		}
		pos.Num++
		return &t.Items[i]
	}
	if v.Stack[at+1].Kind != KindUndef {
		return nil
	}
	o := v.Heap.Get(it.Obj())
	if o.Kind != ObjExoticIter {
		return nil
	}
	ed := o.Exotic()
	if ed == nil || ed.Kind != IterValues {
		return nil
	}

	// Read the next dense element of a plain array and advance.
	t := v.Heap.Get(ed.Target)
	if t.Kind != ObjArray || t.Data() != nil || uint(ed.Pos) >= uint(len(t.Items)) {
		return nil
	}
	el := &t.Items[ed.Pos]
	if el.Kind == KindUninit {
		return nil
	}
	ed.Pos++
	return el
}

// spreadsDirect reports whether array id spreads by copying its items: a
// dense array, not a host source, that the VM walks itself (see
// arrayWalked), so its exotic iterator would yield exactly its items.
func (v *Vm) spreadsDirect(id Id) bool {
	// Read the iterator method first: a getter there may reshape the array.
	if v.Heap.Get(id).Kind != ObjArray || !v.arrayWalked(id) {
		return false
	}

	// Only a plain dense array qualifies.
	obj := v.Heap.Get(id)
	if obj.Flags&FlagSparse != 0 {
		return false
	}
	_, host := obj.Data().(ExoticSource)
	return !host
}
