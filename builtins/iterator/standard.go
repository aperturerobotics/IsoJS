package iterator

import (
	"math"

	"github.com/aperturerobotics/isojs/builtins/array"
	"github.com/aperturerobotics/isojs/vm"
)

// This file adds what standard JavaScript has of Iterator beyond psychoscript:
// Iterator.concat, zip and zipKeyed, and the prototype's chunks, windows,
// includes and join. A session gets them with DefineGlobalThis.

// many is what a helper keeps that has several sources or gathers values.
type many struct {
	// iters are zip's iterators, or concat's iterables.
	iters []vm.Value
	// nexts are zip's next methods, or concat's @@iterator methods.
	nexts []vm.Value
	// open marks zip's iterators that are not done.
	open []bool
	// pad holds what zip gives for an iterator that is done, in longest mode.
	pad []vm.Value
	// keys are the names zipKeyed gives its results under, and keyed marks it.
	keys  []vm.Atom
	keyed bool
	// mode is what zip does once an iterator is done.
	mode zipMode
	// at is concat's next iterable.
	at int
	// buf is the array a chunk or window gathers in, or undefined.
	buf vm.Value
	// size is a chunk's or window's length.
	size int
	// partial lets windows give one short window for a short source.
	partial bool
	// ended marks a source that is done while its last values are out.
	ended bool
}

// zipMode is Iterator.zip's mode option.
type zipMode uint8

const (
	// zipShortest ends with the first iterator that is done.
	zipShortest zipMode = iota
	// zipLongest goes on until all are, padding the others.
	zipLongest
	// zipStrict throws unless all end together.
	zipStrict
)

// traceRefs passes the collector what m holds.
func (m *many) traceRefs(visit func(vm.Value)) {
	for _, list := range [...][]vm.Value{m.iters, m.nexts, m.pad} {
		for _, val := range list {
			visit(val)
		}
	}
	visit(m.buf)
}

// SetupStandard installs the standard's further Iterator methods in v.
func SetupStandard(v *vm.VM) {
	// Add the methods of iterators and of the constructor.
	v.Methods(v.Realm.IterProto, []vm.MethodSpec{
		{Name: "chunks", Length: 1, Fn: itChunks},
		{Name: "windows", Length: 1, Fn: itWindows},
		{Name: "includes", Length: 1, Fn: itIncludes},
		{Name: "join", Length: 1, Fn: itJoin},
	})
	ctor := v.GetGlobal("Iterator")
	v.Methods(ctor.Obj(), []vm.MethodSpec{
		{Name: "concat", Length: 0, Fn: iteratorConcat},
		{Name: "zip", Length: 1, Fn: iteratorZip},
		{Name: "zipKeyed", Length: 1, Fn: iteratorZipKeyed},
	})

	// Name the kinds, and let an iterator that inherits them have its own
	// constructor and tag by assignment.
	overridable(v, v.Realm.IterProto, v.Names.Constructor, "constructor", ctor)
	overridable(v, v.Realm.IterProto, vm.SymToStringTag, "[Symbol.toStringTag]", v.StaticStr("Iterator"))
	_ = v.DefineOwnProperty(v.Realm.IterHelperProto, vm.SymToStringTag, vm.Descriptor{
		Value: v.StaticStr("Iterator Helper"), HasValue: true, Configurable: true, HasConfigurable: true,
	})
}

// overridable defines key of home as an accessor giving val, whose setter
// defines the property on any other object assigned through it
// (SetterThatIgnoresPrototypeProperties).
func overridable(v *vm.VM, home vm.Id, key vm.Atom, name string, val vm.Value) {
	get := v.NativeFunction("get "+name, 0, overriddenGet, val)
	if key == vm.SymToStringTag {
		get = v.NativeFunction("get "+name, 0, iteratorTag, val)
	}
	set := v.NativeFunction("set "+name, 1, setOwn(key), vm.ObjVal(home))
	_ = v.DefineOwnProperty(home, key, vm.Descriptor{
		Get: get, HasGet: true, Set: set, HasSet: true, HasEnumerable: true, Configurable: true, HasConfigurable: true,
	})
}

// overriddenGet is the getter overridable makes.
func overriddenGet(v *vm.VM, _ vm.Value, _ []vm.Value, callee vm.Id) (vm.Value, error) {
	return v.CalleeData(callee), nil
}

// iteratorTag is the getter of Iterator.prototype's tag. The built-in iterators
// inherit from it directly, with no prototype of their own to name them, so it
// gives each its own tag.
func iteratorTag(v *vm.VM, this vm.Value, _ []vm.Value, callee vm.Id) (vm.Value, error) {
	if this.Kind == vm.KindObj {
		switch v.Heap.Get(this.Obj()).Kind {
		case vm.ObjExoticIter, vm.ObjMapIter, vm.ObjGenerator:
			return v.StaticStr(v.TagOf(this)), nil
		}
	}
	return v.CalleeData(callee), nil
}

// setOwn returns the setter overridable makes for key, whose data is the home.
//
//go:noinline
func setOwn(key vm.Atom) vm.HostFn {
	return func(v *vm.VM, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
		// The home keeps its own value.
		if this.Kind != vm.KindObj || this.Obj() == v.CalleeData(callee).Obj() {
			return vm.UndefVal(), v.ThrowTypeError("Cannot set '" + v.Atoms.Text(key) + "' of " + v.DescribeValue(this) + ".")
		}
		val := vm.Arg(args, 0)
		_, own, err := v.SlotFor(this.Obj(), key)
		if err != nil {
			return vm.UndefVal(), err
		}
		if own {
			ok, err := v.SetFor(this.Obj(), key, val, this)
			if err == nil && !ok {
				err = v.ThrowTypeError("Cannot assign to read only property '" + v.Atoms.Text(key) + "'.")
			}
			return vm.UndefVal(), err
		}
		return vm.UndefVal(), v.DefineOwnProperty(this.Obj(), key, vm.Descriptor{
			Value: val, HasValue: true, Writable: true, HasWritable: true,
			Enumerable: true, HasEnumerable: true, Configurable: true, HasConfigurable: true,
		})
	}
}

// openChecked is getDirect of a method's receiver this, with check testing the
// method's arguments. In standard JavaScript the check comes first and its
// failure closes this; in psychoscript next is read first and nothing closes.
func openChecked(v *vm.VM, this vm.Value, check func() error) (iter, next vm.Value, err error) {
	if !v.Standard() || this.Kind != vm.KindObj {
		if iter, next, err = getDirect(v, this); err == nil {
			err = check()
		}
		return iter, next, err
	}
	if err := check(); err != nil {
		return vm.UndefVal(), vm.UndefVal(), closeOnError(v, this, err)
	}
	return getDirect(v, this)
}

// lengthArg reads a chunk's or window's length, which is not converted.
func lengthArg(v *vm.VM, val vm.Value, name string) (int, error) {
	if val.Kind != vm.KindNum || val.Num != math.Trunc(val.Num) || math.IsInf(val.Num, 0) {
		return 0, v.ThrowTypeError("Iterator.prototype." + name + " expects an integer length, received " + v.DescribeValue(val) + ".")
	}
	if val.Num < 1 || val.Num > math.MaxUint32 {
		return 0, v.ThrowRangeError("Iterator.prototype." + name + " expects a length from 1 to 4294967295, received " + vm.NumToString(val.Num) + ".")
	}
	return int(val.Num), nil
}

// itChunks is Iterator.prototype.chunks: arrays of size values, the last one
// shorter when the values run out.
func itChunks(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	m := &many{}
	size := vm.Arg(args, 0)
	return gather(v, this, m, HelperChunks, func() (err error) {
		m.size, err = lengthArg(v, size, "chunks")
		return err
	})
}

// itWindows is Iterator.prototype.windows: every run of size neighbours.
func itWindows(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	m := &many{}
	size, undersized := vm.Arg(args, 0), vm.Arg(args, 1)
	return gather(v, this, m, HelperWindows, func() (err error) {
		if m.size, err = lengthArg(v, size, "windows"); err != nil || undersized.Kind == vm.KindUndef {
			return err
		}
		if undersized.Kind == vm.KindStr {
			switch v.Text(undersized.Str()) {
			case "allow-partial":
				m.partial = true
				return nil
			case "only-full":
				return nil
			}
		}
		return v.ThrowTypeError("Iterator.prototype.windows expects \"only-full\" or \"allow-partial\", received " + v.DescribeValue(undersized) + ".")
	})
}

// gather makes the helper of itChunks and itWindows.
func gather(v *vm.VM, this vm.Value, m *many, op HelperOp, check func() error) (vm.Value, error) {
	iter, next, err := openChecked(v, this, check)
	if err != nil {
		return vm.UndefVal(), err
	}
	return primed(v, &Helper{Iter: iter, Next: next, Op: op, State: HelperStart, Site: v.CalleeName(), many: m}), nil
}

// skip steps h's source past one value, which standard JavaScript does not read.
func (l *helperLoop) skip(v *vm.VM, h *Helper) (bool, error) {
	if !v.Standard() || steppedDirectly(v, h.Iter) {
		_, done, err := l.next(v, h)
		return done, err
	}
	if err := l.edge(v); err != nil {
		return true, err
	}
	return stepDone(v, h.Iter, h.Next, h.siteName())
}

// largeWindow is the size from which each window checks the clock.
const largeWindow = 1024

// gathered yields a gathering helper's next array.
func (l *helperLoop) gathered(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	m := h.many
	for !m.ended {
		// Take a value; the values left at the end may make a short array.
		val, done, err := l.next(v, h)
		if err != nil {
			return vm.UndefVal(), true, err
		}
		if done {
			m.ended = true
			short := m.buf
			m.buf = vm.UndefVal()
			if short.Kind == vm.KindUndef || h.Op == HelperWindows && (!m.partial || len(v.Obj(short.Obj()).Items) == m.size) {
				break
			}
			return short, false, nil
		}
		l.back = true

		// Add it, dropping a full window's first value.
		if m.buf.Kind == vm.KindUndef {
			m.buf = v.NewArray(nil)
		}
		obj := v.Heap.Get(m.buf.Obj())
		if len(obj.Items) == m.size {
			obj.Items = append(obj.Items[:0], obj.Items[1:]...)
		}
		if len(obj.Items) >= v.MaxArrayLength() {
			return vm.UndefVal(), true, closeOnError(v, h.Iter, v.ThrowRangeError("Invalid array length"))
		}
		obj.Items = v.Heap.AppendItems(obj.Items, val)
		v.MarkContained(val)
		if len(obj.Items) < m.size {
			continue
		}

		// Give a full chunk itself, and a copy of a full window. A large copy
		// takes the time of many steps, so it checks the clock.
		full := m.buf
		if h.Op == HelperWindows {
			if m.size >= largeWindow {
				if err := v.BudgetPoint(0, 0); err != nil {
					return vm.UndefVal(), true, err
				}
			}
			return vm.ObjVal(v.NewArrayCopy(obj.Items)), false, nil
		}
		m.buf = vm.UndefVal()
		return full, false, nil
	}
	return vm.UndefVal(), true, nil
}

// itIncludes is Iterator.prototype.includes: whether a value after the first
// skipped ones is the one searched for.
func itIncludes(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Check how many to skip, which is not converted.
	site := v.CalleeName()
	want, skip := vm.Arg(args, 0), vm.Arg(args, 1)
	iter, next, err := openChecked(v, this, func() error {
		switch {
		case skip.Kind == vm.KindUndef:
			skip = vm.NumVal(0)
		case skip.Kind != vm.KindNum || skip.Num != math.Trunc(skip.Num):
			return v.ThrowTypeError("Iterator.prototype.includes expects an integer count, received " + v.DescribeValue(skip) + ".")
		case skip.Num < 0 || skip.Num > 1<<53-1 && !math.IsInf(skip.Num, 1):
			return v.ThrowRangeError("Iterator.prototype.includes expects a non-negative safe integer, received " + vm.NumToString(skip.Num) + ".")
		}
		return nil
	})
	if err != nil {
		return vm.UndefVal(), err
	}

	// Step to the value, closing the iterator once it is found.
	for i := 0.0; ; i++ {
		val, done, err := consumeStep(v, iter, next, site)
		if err != nil || done {
			return vm.BoolVal(false), err
		}
		if i >= skip.Num && v.SameValueZero(val, want) {
			return vm.BoolVal(true), closeRecord(v, iter)
		}
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
}

// joinText is ToString of val, which a symbol does not convert by.
func joinText(v *vm.VM, val vm.Value) (string, error) {
	if val.Kind == vm.KindSym {
		return "", v.ThrowTypeError("Cannot convert a Symbol value to a string")
	}
	return v.ToString(val)
}

// itJoin is Iterator.prototype.join: the values' text with sep between.
func itJoin(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Convert the separator.
	site := v.CalleeName()
	sep, sepArg := ",", vm.Arg(args, 0)
	iter, next, err := openChecked(v, this, func() (err error) {
		if sepArg.Kind != vm.KindUndef {
			sep, err = joinText(v, sepArg)
		}
		return err
	})
	if err != nil {
		return vm.UndefVal(), err
	}

	// Gather each value's text in an array, which the heap meter counts.
	texts := v.NewArray(nil)
	defer v.Release(v.Hold(texts))
	for {
		val, done, err := consumeStep(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			s, err := array.Join(v, texts.Obj(), sep)
			if err != nil {
				return vm.UndefVal(), err
			}
			return v.StrVal(s), nil
		}
		text := ""
		if !val.IsNullish() {
			if text, err = joinText(v, val); err != nil {
				return vm.UndefVal(), closeOnError(v, iter, err)
			}
		}
		obj := v.Heap.Get(texts.Obj())
		if len(obj.Items) >= v.MaxArrayLength() {
			return vm.UndefVal(), closeOnError(v, iter, v.ThrowRangeError("Invalid string length"))
		}
		s := v.StrVal(text)
		obj = v.Heap.Get(texts.Obj())
		obj.Items = v.Heap.AppendItems(obj.Items, s)
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
}

// iteratorConcat is Iterator.concat: the values of each iterable in turn. Each
// iterable's method is read now and called when its turn comes.
func iteratorConcat(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// The helper holds each item and its method while later ones are read.
	m := &many{}
	h := newHelper(v, &Helper{Op: HelperConcat, State: HelperStart, Site: v.CalleeName(), many: m})
	defer v.Release(v.Hold(h))
	for _, item := range append([]vm.Value(nil), args...) {
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
		if item.Kind != vm.KindObj {
			return vm.UndefVal(), v.ThrowTypeError("Iterator.concat expects iterable objects, received " + v.DescribeValue(item) + ".")
		}
		method, err := iterMethod(v, item, "Iterator.concat")
		if err != nil {
			return vm.UndefVal(), err
		}
		m.iters, m.nexts = append(m.iters, item), append(m.nexts, method)
	}
	return h, nil
}

// iterMethod reads object item's @@iterator method for built-in name.
func iterMethod(v *vm.VM, item vm.Value, name string) (vm.Value, error) {
	method, err := v.Get(item.Obj(), symIter(v))
	if err == nil && !v.IsCallable(method) {
		err = v.ThrowTypeError(name + " expects an iterable, received " + v.DescribeValue(item) + ".")
	}
	return method, err
}

// openIter calls method on item for an iterator and reads its next.
func openIter(v *vm.VM, item, method vm.Value) (iter, next vm.Value, err error) {
	if iter, err = v.InvokeCounted(method, item, nil); err != nil {
		return iter, next, err
	}
	return getDirect(v, iter)
}

// concat yields the next value of the iterable whose turn it is.
func (l *helperLoop) concat(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	m := h.many
	for {
		// Open the next iterable, if one is left.
		if !h.HasInner {
			if m.at == len(m.iters) {
				return vm.UndefVal(), true, nil
			}
			iter, next, err := openIter(v, m.iters[m.at], m.nexts[m.at])
			if err != nil {
				return vm.UndefVal(), true, err
			}
			m.at++
			h.InnerIter, h.InnerNext, h.HasInner = iter, next, true
		}

		// Step it.
		if err := l.edge(v); err != nil {
			return vm.UndefVal(), true, err
		}
		val, done, err := stepRecord(v, h.InnerIter, h.InnerNext, h.siteName())
		if err != nil || !done {
			h.HasInner = err == nil
			return val, err != nil, err
		}
		h.HasInner = false
		if err := v.Step(); err != nil {
			return vm.UndefVal(), true, err
		}
	}
}

// zipOptions reads zip's mode, and its padding option in longest mode.
func zipOptions(v *vm.VM, m *many, name string, args []vm.Value) (padding vm.Value, err error) {
	// Both arguments must be objects, but for absent options.
	iterables, options := vm.Arg(args, 0), vm.Arg(args, 1)
	padding = vm.UndefVal()
	if iterables.Kind != vm.KindObj {
		return padding, v.ThrowTypeError(name + " expects an object of iterables, received " + v.DescribeValue(iterables) + ".")
	}
	if options.Kind == vm.KindUndef {
		return padding, nil
	}
	if options.Kind != vm.KindObj {
		return padding, v.ThrowTypeError(name + " expects an options object, received " + v.DescribeValue(options) + ".")
	}

	// The mode is one of three strings, and is not converted.
	mode, err := v.Get(options.Obj(), v.Atoms.Intern("mode"))
	if err != nil || mode.Kind == vm.KindUndef {
		return padding, err
	}
	text := ""
	if mode.Kind == vm.KindStr {
		text = v.Text(mode.Str())
	}
	switch text {
	case "shortest":
		return padding, nil
	case "strict":
		m.mode = zipStrict
		return padding, nil
	case "longest":
		m.mode = zipLongest
	default:
		return padding, v.ThrowTypeError(name + " expects the mode \"shortest\", \"longest\" or \"strict\", received " + v.DescribeValue(mode) + ".")
	}
	padding, err = v.Get(options.Obj(), v.Atoms.Intern("padding"))
	if err == nil && padding.Kind != vm.KindUndef && padding.Kind != vm.KindObj {
		err = v.ThrowTypeError(name + " expects a padding object, received " + v.DescribeValue(padding) + ".")
	}
	return padding, err
}

// add opens val as zip's next iterator, of at most as many as a row can hold.
func (m *many) add(v *vm.VM, val vm.Value, name string) error {
	// Refuse one more than an array can hold before opening it.
	if len(m.iters) >= v.MaxArrayLength() {
		return v.ThrowRangeError("Invalid array length")
	}
	iter, next, _, err := getFlattenable(v, val, false, name, name)
	if err != nil {
		return err
	}
	m.iters, m.nexts, m.open = append(m.iters, iter), append(m.nexts, next), append(m.open, true)
	return nil
}

// closeAll closes zip's open iterators, the last first, and returns err or else
// the first failure of a close, unless the run ends first.
func (m *many) closeAll(v *vm.VM, err error) error {
	for i := len(m.iters) - 1; i >= 0 && v.Fatal == nil; i-- {
		if over := v.Step(); over != nil {
			return over
		}
		if !m.open[i] {
			continue
		}
		m.open[i] = false
		if failed := closeIter(v, m.iters[i]); err == nil {
			err = failed
		}
	}
	return err
}

// iteratorZip is Iterator.zip: arrays of one value from each iterable.
func iteratorZip(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the options into the helper.
	const name = "Iterator.zip"
	m := &many{}
	h := newHelper(v, &Helper{Op: HelperZip, State: HelperStart, Site: v.CalleeName(), many: m})
	defer v.Release(v.Hold(h))
	list := vm.Arg(args, 0)
	padding, err := zipOptions(v, m, name, args)
	if err != nil {
		return vm.UndefVal(), err
	}
	v.Hold(padding)

	// Open the list of iterables.
	method, err := iterMethod(v, list, name)
	if err != nil {
		return vm.UndefVal(), err
	}
	source, next, err := openIter(v, list, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	v.Hold(source)
	v.Hold(next)

	// Open each iterable it lists.
	for {
		val, done, err := stepRecord(v, source, next, name)
		if err != nil {
			return vm.UndefVal(), m.closeAll(v, err)
		}
		if done {
			break
		}
		if err := m.add(v, val, name); err != nil {
			return vm.UndefVal(), closeOnError(v, source, m.closeAll(v, err))
		}
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	if m.mode != zipLongest {
		return h, nil
	}

	// Without padding each short iterator gives undefined.
	m.pad = make([]vm.Value, len(m.iters))
	if padding.Kind == vm.KindUndef {
		return h, nil
	}

	// Take a padding value for each, closing the padding if it has more.
	if method, err = iterMethod(v, padding, name); err != nil {
		return vm.UndefVal(), m.closeAll(v, err)
	}
	if source, next, err = openIter(v, padding, method); err != nil {
		return vm.UndefVal(), m.closeAll(v, err)
	}
	v.Hold(source)
	v.Hold(next)
	for i := range m.pad {
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
		val, done, err := stepRecord(v, source, next, name)
		if err != nil {
			return vm.UndefVal(), m.closeAll(v, err)
		}
		if done {
			return h, nil
		}
		m.pad[i] = val
	}
	if err := closeIter(v, source); err != nil {
		return vm.UndefVal(), m.closeAll(v, err)
	}
	return h, nil
}

// iteratorZipKeyed is Iterator.zipKeyed: objects of one value from each
// iterable, under the iterable's key.
func iteratorZipKeyed(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the options into the helper.
	const name = "Iterator.zipKeyed"
	m := &many{keyed: true}
	h := newHelper(v, &Helper{Op: HelperZip, State: HelperStart, Site: v.CalleeName(), many: m})
	defer v.Release(v.Hold(h))
	from := vm.Arg(args, 0)
	padding, err := zipOptions(v, m, name, args)
	if err != nil {
		return vm.UndefVal(), err
	}
	v.Hold(padding)

	// Open the iterable of each enumerable key that has one.
	keys, err := v.ListKeys(nil, from.Obj(), true)
	if err != nil {
		return vm.UndefVal(), err
	}
	for _, k := range keys {
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
		s, ok, err := v.SlotFor(from.Obj(), k)
		if err != nil {
			return vm.UndefVal(), m.closeAll(v, err)
		}
		if !ok || !s.Enumerable {
			continue
		}
		val, err := v.Get(from.Obj(), k)
		if err != nil {
			return vm.UndefVal(), m.closeAll(v, err)
		}
		if val.Kind == vm.KindUndef {
			continue
		}
		if err := m.add(v, val, name); err != nil {
			return vm.UndefVal(), m.closeAll(v, err)
		}
		m.keys = append(m.keys, k)
	}
	if m.mode != zipLongest {
		return h, nil
	}

	// Read each key's padding.
	m.pad = make([]vm.Value, len(m.keys))
	for i, k := range m.keys {
		if padding.Kind == vm.KindUndef {
			break
		}
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
		if m.pad[i], err = v.Get(padding.Obj(), k); err != nil {
			return vm.UndefVal(), m.closeAll(v, err)
		}
	}
	return h, nil
}

// zip yields one value of each iterator.
func (l *helperLoop) zip(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	// A zip of nothing is done at once.
	m := h.many
	if len(m.iters) == 0 {
		return vm.UndefVal(), true, nil
	}

	// Step each iterator, keeping the values where the collector sees them.
	if err := l.edge(v); err != nil {
		return vm.UndefVal(), true, err
	}
	row := v.NewArray(nil)
	defer v.Release(v.Hold(row))
	live := 0
	for i := range m.iters {
		if err := v.Step(); err != nil {
			return vm.UndefVal(), true, err
		}

		// An iterator that ended gives its padding.
		var val vm.Value
		if m.open[i] {
			var done bool
			var err error
			if val, done, err = stepRecord(v, m.iters[i], m.nexts[i], h.siteName()); err != nil {
				m.open[i] = false
				return vm.UndefVal(), true, m.closeAll(v, err)
			}
			if done {
				m.open[i] = false
				switch m.mode {
				case zipShortest:
					return vm.UndefVal(), true, m.closeAll(v, nil)
				case zipStrict:
					return vm.UndefVal(), true, m.endStrict(v, i, h.siteName())
				}
			}
		}
		if m.open[i] {
			live++
		} else {
			val = m.pad[i]
		}
		obj := v.Heap.Get(row.Obj())
		obj.Items = v.Heap.AppendItems(obj.Items, val)
		v.MarkContained(val)
	}
	if live == 0 {
		return vm.UndefVal(), true, nil
	}
	if !m.keyed {
		return row, false, nil
	}

	// Give a keyed row as an object without a prototype.
	out := v.Plain(vm.NoID)
	for i, k := range m.keys {
		if err := v.Step(); err != nil {
			return vm.UndefVal(), true, err
		}
		v.Define(out, k, v.Heap.Get(row.Obj()).Items[i])
	}
	return vm.ObjVal(out), false, nil
}

// endStrict ends a strict zip whose iterator i is done: the ones before it must
// not have given a value, and the ones after it must be done too.
func (m *many) endStrict(v *vm.VM, i int, site string) error {
	uneven := "Iterator.zip iterators ended at different lengths in strict mode."
	if i != 0 {
		return m.closeAll(v, v.ThrowTypeError(uneven))
	}
	for k := 1; k < len(m.iters); k++ {
		if err := v.Step(); err != nil {
			return err
		}
		done, err := stepDone(v, m.iters[k], m.nexts[k], site)
		if err != nil || done {
			m.open[k] = false
		}
		if err != nil {
			return m.closeAll(v, err)
		}
		if !done {
			return m.closeAll(v, v.ThrowTypeError(uneven))
		}
	}
	return nil
}

// stepDone calls next on iter and reads only whether it is done.
func stepDone(v *vm.VM, iter, next vm.Value, site string) (bool, error) {
	// The result's value is never read.
	if !v.IsCallable(next) {
		return false, v.ThrowTypeError(site + " is not a function.")
	}
	res, err := v.InvokeCounted(next, iter, nil)
	if err != nil {
		return false, err
	}
	if res.Kind != vm.KindObj {
		return false, v.ThrowTypeError("Iterator next() result must be an object.")
	}
	done, err := v.GetCalling(res.Obj(), v.Names.Done)
	return v.Truthy(done), err
}

// closeMany closes what helper h of several sources has open: concat's current
// iterator, all of zip's, or the source of a gathering helper that is not done.
func (h *Helper) closeMany(v *vm.VM) error {
	switch {
	case h.Op == HelperZip:
		return h.many.closeAll(v, nil)
	case h.Op == HelperConcat && h.HasInner:
		h.HasInner = false
		return closeRecord(v, h.InnerIter)
	case h.Op == HelperConcat || h.many.ended:
		return nil
	}
	return closeRecord(v, h.Iter)
}
