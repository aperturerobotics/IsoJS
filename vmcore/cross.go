package vmcore

// Crossing to the host.
//
// The program's result crosses as JSON: plain data on a native fast path
// (Fast), or, for a value holding a promise, a toJSON of the program's, a
// program getter, or shared objects revisited too often, through a resumable
// walk (Start, Advance) that awaits each promise it meets. The walk is a heap
// object (object.KindCross), so a run suspended while it awaits keeps it, and
// it spends the fuel bytecode would spend, in the same order. A program
// toJSON or getter it meets runs from a native frame (CrossFrameStep), so it
// can park and suspend like any call from bytecode.
//
// A host call whose arguments hold promises that have not fulfilled waits
// for each in turn, then calls its function again with the same arguments:
// asynchronously, settling a promise (WaitAsync), or synchronously, parking
// the frames above it (WaitSync).

import (
	"fmt"
	"math"
	"strconv"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Native frame members of the crossing.
const (
	// SubCross is the walk's native frame (see CrossFrameStep).
	SubCross uint16 = 20
	// SubHostWait is a synchronous host call's wait (see WaitStep).
	SubHostWait uint16 = 21
)

// NativeFuel is the fuel a call into native code spends.
const NativeFuel = 50

// revisits is how many visits of objects seen already the fast path allows:
// it gives up at the last.
const revisits uint32 = 2048

// Fixed crossing messages.
const (
	circularMessage   = "Converting circular structure to JSON."
	bigIntJSONMessage = "Do not know how to serialize a BigInt"
	notRunningMessage = "The crossing is not running."
	cantWaitFormat    = "%s(...) can't wait for a promise in its arguments here, in a callback or a generator; await it first."
)

// Waiting is what a suspended walk waits on.
type Waiting uint8

// What a walk waits on.
const (
	// WaitingNo waits on nothing.
	WaitingNo Waiting = iota
	// WaitingRoot awaits the root, a thenable, before it is walked.
	WaitingRoot
	// WaitingValue awaits a promise the innermost visit met.
	WaitingValue
	// WaitingGetter waits for a program getter the innermost visit's read
	// met, whose value is the read's.
	WaitingGetter
)

// StepKind is where a visit is.
type StepKind uint8

// Visit positions.
const (
	// StepStart has not entered a container yet.
	StepStart StepKind = iota
	// StepArray is inside an array's loop.
	StepArray
	// StepObject is inside an object's loop over Names.
	StepObject
)

// Cross is a walk in progress: the values it crosses (Roots), what it has
// crossed of them, and the visits running now, outermost first.
type Cross struct {
	// Roots are the values the walk crosses, taken in order.
	Roots []value.Value
	// Crossed holds what the walk made of each root it has finished, in order.
	Crossed []value.Value
	// Stack holds the visits running now, outermost first.
	Stack []Visit
	// Ancestors are the containers the walk is inside, for the circular
	// check.
	Ancestors []value.Value
	// Waiting tells what the walk awaits, if anything.
	Waiting Waiting
	// Owed is set when a resumed walk owes its loop a back-edge, spent when
	// the walk yields or ends again.
	Owed bool
}

// FastKind is what the fast path made of a value.
type FastKind uint8

// Fast path outcomes.
const (
	// FastJSON is the value's JSON.
	FastJSON FastKind = iota
	// FastWalkNeeded needs the walk.
	FastWalkNeeded
)

// ---------------------------------------------------------------------------
// The fast path
// ---------------------------------------------------------------------------

// Fast makes v's JSON for the host without running program code, or tells
// that the walk is needed: for a promise, a program toJSON or getter, a
// BigInt with a toJSON, or too many revisits of shared objects. A circular
// value, one too deep, or a BigInt without toJSON fails.
func Fast(vm *VM, v value.Value) (FastResult, error) {
	// A primitive crosses at once; otherwise try the flat object shortcut, then a
	// depth-limited walk that gives up when the full walk is needed.
	switch v.Kind {
	case value.KindUndef, value.KindUninit:
		return FastResult{Kind: FastJSON}, nil
	case value.KindNull, value.KindBool, value.KindNum, value.KindStr:
		d, _ := plainScalar(vm, v)
		return FastResult{Kind: FastJSON, Data: &d}, nil
	}
	if d, ok := flat(vm, v); ok {
		return FastResult{Kind: FastJSON, Data: &d}, nil
	}
	w := fastWalk{
		seen:     make(map[value.Id]struct{}),
		revisits: revisits,
		max:      uint32(vm.MaxValueDepth),
	}
	d, walk, err := w.visit(vm, v, 0)
	switch {
	case err != nil:
		return FastResult{}, err
	case walk:
		return FastResult{Kind: FastWalkNeeded}, nil
	}
	return FastResult{Kind: FastJSON, Data: d}, nil
}

// number is a number's JSON: null when it is not finite.
func number(n float64) Data {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return Data{Kind: DataNull}
	}
	if n == 0 {
		n = 0 // -0 crosses as 0
	}
	return Data{Kind: DataNumber, Number: n}
}

// stringData is a string's JSON.
func stringData(vm *VM, s value.StrId) Data {
	return Data{Kind: DataString, String: vm.Text(s)}
}

// flat is the JSON of a plain object of at most four data properties, all
// primitives, without its own toJSON.
func flat(vm *VM, v value.Value) (Data, bool) {
	// Only a plain object of Object.prototype qualifies: no program accessors, at
	// most four properties, and no toJSON of its own.
	id, ok := v.AsObj()
	if !ok {
		return Data{}, false
	}
	o := &vm.Heap[id]
	if _, ordinary := o.Kind.(*object.KindOrdinary); !ordinary ||
		o.Proto == nil || *o.Proto != vm.Realm.ObjectProto ||
		o.Props.Len() > 4 || o.Flags&object.FlagAccessors != 0 {
		return Data{}, false
	}
	if _, has := o.Props.Find(vm.Names.ToJSON); has {
		return Data{}, false
	}

	// Copy the enumerable string-keyed primitives in order, leaving out undefined
	// values and __proto__; an accessor or any other value disqualifies it.
	props := o.Props.Items.Slice()
	out := make([]DataField, 0, len(props))
	for i := range props {
		p := &props[i]
		if p.Flags&object.FlagAccessor != 0 {
			return Data{}, false
		}
		if p.Flags&object.FlagEnumerable == 0 || IsSymbolAtom(p.Key) {
			continue
		}
		k := vm.Strings.Text(p.Key)
		if k == "__proto__" {
			continue
		}
		var d Data
		switch pv := p.Value(); pv.Kind {
		case value.KindUndef, value.KindUninit:
			continue
		case value.KindNull, value.KindBool, value.KindNum, value.KindStr:
			d, _ = plainScalar(vm, pv)
		default:
			return Data{}, false
		}
		out = append(out, DataField{Key: k, Value: d})
	}
	return Data{Kind: DataObject, Fields: out}, true
}

// fastWalk is the fast path's walk over a value.
type fastWalk struct {
	seen      map[value.Id]struct{}
	ancestors []value.Id
	revisits  uint32
	// max is the depth it allows: the run's MaxValueDepth.
	max uint32
}

// visitedKind is what fastWalk.step made of a value.
type visitedKind uint8

const (
	// visitedDone is the value's JSON.
	visitedDone visitedKind = iota
	// visitedWalk needs the walk.
	visitedWalk
	// visitedOpen is an object whose children are copied next.
	visitedOpen
)

// visit returns cur's JSON (nil for undefined), or walk set when the walk is
// needed.
func (w *fastWalk) visit(vm *VM, cur value.Value, depth uint32) (d *Data, walk bool, err error) {
	// Classify cur first; a finished or walk-needing value ends here, and an
	// object to open has its children copied.
	kind, d, id, err := w.step(vm, cur, depth)
	switch {
	case err != nil:
		return nil, false, err
	case kind == visitedWalk:
		return nil, true, nil
	case kind == visitedDone:
		return d, false, nil
	}
	w.ancestors = append(w.ancestors, id)
	switch vm.Heap[id].Kind.(type) {
	case *object.KindArray, *object.KindSet:
		d, walk, err = w.items(vm, id, depth)
	default:
		d, walk, err = w.fields(vm, id, depth)
	}
	w.ancestors = w.ancestors[:len(w.ancestors)-1]
	return d, walk, err
}

// done is a finished step's JSON.
func done(d Data) (visitedKind, *Data, value.Id, error) { return visitedDone, &d, 0, nil }

// step classifies cur: its JSON, a need for the walk, or an object to open.
func (w *fastWalk) step(vm *VM, cur value.Value, depth uint32) (visitedKind, *Data, value.Id, error) {
	// Past the depth limit the value throws; primitives and symbols are finished
	// at once, and a BigInt needs the walk if it has a toJSON.
	if depth > w.max {
		return 0, nil, 0, throwErr(vm.RangeError(fmt.Sprintf("Value exceeds the maximum depth of %d.", w.max)))
	}
	switch cur.Kind {
	case value.KindUndef, value.KindUninit:
		return visitedDone, nil, 0, nil
	case value.KindNull, value.KindBool, value.KindNum, value.KindStr:
		d, _ := plainScalar(vm, cur)
		return done(d)
	case value.KindSym:
		return done(Data{Kind: DataObject})
	case value.KindBig:
		// A BigInt crosses only through the program's toJSON, which the
		// walk calls.
		if vm.BigIntHasToJSON {
			return visitedWalk, nil, 0, nil
		}
		return 0, nil, 0, throwErr(vm.TypeError(bigIntJSONMessage))
	}
	id := cur.Obj
	o := &vm.Heap[id]
	if o.IsCallable() {
		return visitedDone, Marked(vm), 0, nil
	}
	_, isError := o.Kind.(*object.KindError)
	switch o.Kind.(type) {
	case *object.KindPromise:
		return visitedWalk, nil, 0, nil
	}

	// Program getters run in the walk; a revisit of a shared object is counted.
	if o.Flags&object.FlagAccessors != 0 || vm.HasProgramGetter(id, vm.Names.ToJSON) ||
		(isError && (vm.HasProgramGetter(id, vm.Names.Name) || vm.HasProgramGetter(id, vm.Names.Message))) {
		return visitedWalk, nil, 0, nil
	}
	if _, seen := w.seen[id]; seen {
		w.revisits--
		if w.revisits == 0 {
			return visitedWalk, nil, 0, nil
		}
	} else {
		w.seen[id] = struct{}{}
	}

	// Read the value's toJSON, unless it is a plain object without its own, and
	// use a built-in Date or URL toJSON without calling it.
	toJSON := value.Undef()
	if _, own := vm.Heap[id].Props.Find(vm.Names.ToJSON); own || !isPlain(vm, id) {
		r := vm.Get(cur, vm.Names.ToJSON)
		if r.Threw {
			return 0, nil, 0, throwErr(r.Value)
		}
		toJSON = r.Value
	}
	if vm.IsCallable(toJSON) {
		if d, ok := builtinToJSON(vm, id, toJSON); ok {
			return done(d)
		}
		return visitedWalk, nil, 0, nil
	}

	// A bytes view, URLSearchParams or Headers cross as their host JSON, a cycle
	// through an ancestor throws, and anything else is opened.
	switch vm.Heap[id].Kind.(type) {
	case *object.KindBytes:
		if r := exoticJSON(vm, cur); r.Threw {
			return 0, nil, 0, throwErr(r.Value)
		}
		return visitedWalk, nil, 0, nil
	case *object.KindSearchParams, *object.KindHeaders:
		r := exoticJSON(vm, cur)
		if r.Threw {
			return 0, nil, 0, throwErr(r.Value)
		}
		if d, ok := plainJSON(vm, r.Value); ok {
			return done(d)
		}
		return done(Data{Kind: DataNull})
	}
	for _, a := range w.ancestors {
		if a == id {
			return 0, nil, 0, throwErr(vm.TypeError(circularMessage))
		}
	}
	if _, isArray := vm.Heap[id].Kind.(*object.KindArray); isArray {
		if err := vm.Densify(id); err != nil {
			return 0, nil, 0, err
		}
	}
	return visitedOpen, nil, id, nil
}

// items is an array's items, or a Set's, as a JSON array.
func (w *fastWalk) items(vm *VM, id value.Id, depth uint32) (*Data, bool, error) {
	elems := containerItems(vm, id)
	out := make([]Data, 0, len(elems))
	for _, item := range elems {
		d, walk, err := w.visit(vm, item, depth+1)
		if err != nil || walk {
			return nil, walk, err
		}
		if d == nil {
			out = append(out, Data{Kind: DataNull})
		} else {
			out = append(out, *d)
		}
	}
	return &Data{Kind: DataArray, Items: out}, false, nil
}

// fields is an object's own enumerable data, an error's name and message
// first.
func (w *fastWalk) fields(vm *VM, id value.Id, depth uint32) (*Data, bool, error) {
	// An error's name and message come first, then the object's own enumerable
	// entries.
	_, isError := vm.Heap[id].Kind.(*object.KindError)
	nk, mk := vm.Names.Name, vm.Names.Message
	var entries []Entry
	if isError {
		entries = append(entries, Entry{Key: nk, Value: vm.GetObj(id, nk)}, Entry{Key: mk, Value: vm.GetObj(id, mk)})
	}
	entries = append(entries, vm.OwnEntries(id)...)
	out := make([]DataField, 0, len(entries))
	for _, e := range entries {
		name := vm.Strings.Text(e.Key)
		if name == "__proto__" {
			continue
		}
		d, walk, err := w.visit(vm, e.Value, depth+1)
		if err != nil || walk {
			return nil, walk, err
		}
		if d == nil {
			continue
		}
		// An error's own name or message, after the two read first, keeps
		// their place.
		if isError && (e.Key == nk || e.Key == mk) {
			if i := fieldIndex(out, name, 2); i >= 0 {
				out[i].Value = *d
				continue
			}
		}
		out = append(out, DataField{Key: name, Value: *d})
	}
	return &Data{Kind: DataObject, Fields: out}, false, nil
}

// fieldIndex returns the index of key among the first n fields, or -1.
func fieldIndex(fields []DataField, key string, n int) int {
	for i := 0; i < len(fields) && i < n; i++ {
		if fields[i].Key == key {
			return i
		}
	}
	return -1
}

// containerItems returns an array's items, holes as undefined, or a Set's
// members.
func containerItems(vm *VM, id value.Id) []value.Value {
	switch k := vm.Heap[id].Kind.(type) {
	case *object.KindArray:
		out := make([]value.Value, len(k.Items))
		for i, v := range k.Items {
			if v.Kind == value.KindUninit {
				v = value.Undef()
			}
			out[i] = v
		}
		return out
	case *object.KindSet:
		if k.Map == nil {
			return nil
		}
		var out []value.Value
		for key := range k.Map.Iter() {
			out = append(out, key)
		}
		return out
	}
	return nil
}

// Marked is a function's JSON in the result: the function marker under
// TranslateFunctionsMarker; otherwise nil, as it is left out.
func Marked(vm *VM) *Data {
	if vm.TranslateFunctions == TranslateFunctionsMarker {
		return &Data{Kind: DataFunctionMarker}
	}
	return nil
}

// isPlain reports whether id is an object {} makes: ordinary, inheriting
// Object.prototype.
func isPlain(vm *VM, id value.Id) bool {
	o := &vm.Heap[id]
	_, ordinary := o.Kind.(*object.KindOrdinary)
	return ordinary && o.Proto != nil && *o.Proto == vm.Realm.ObjectProto
}

// builtinToJSON is the JSON of a Date or URL id whose toJSON f is its
// prototype's, made without calling it, even when the program replaced the
// prototype's method; false for anything else.
func builtinToJSON(vm *VM, id value.Id, f value.Value) (Data, bool) {
	// Only a Date or URL qualifies, and only while f is the very function its
	// prototype holds.
	var proto value.Id
	switch vm.Heap[id].Kind.(type) {
	case *object.KindDate:
		proto = vm.Realm.DateProto
	case *object.KindUrl:
		proto = vm.Realm.URLProto
	default:
		return Data{}, false
	}
	if proto == NoObject {
		return Data{}, false
	}
	own, ok := vm.GetObj(proto, vm.Names.ToJSON).AsObj()
	if fid, isObj := f.AsObj(); !ok || !isObj || own != fid {
		return Data{}, false
	}
	switch k := vm.Heap[id].Kind.(type) {
	case *object.KindDate:
		if !math.IsNaN(k.Time) && !math.IsInf(k.Time, 0) {
			return Data{Kind: DataString, String: vm.dateISOString(k.Time)}, true
		}
	case *object.KindUrl:
		if k.Data != nil {
			return Data{Kind: DataString, String: k.Data.URL}, true
		}
	}
	return Data{Kind: DataNull}, true
}

// exoticJSON is a standard-library object's JSON value at the boundary, by
// the ExoticJSONValue hook; an empty object without it.
func exoticJSON(vm *VM, v value.Value) Result {
	if vm.ExoticJSONValue != nil {
		return vm.ExoticJSONValue(vm, v, true)
	}
	return OkResult(value.ObjVal(vm.NewObject()))
}

// plainJSON is what the walk built as host JSON; false for undefined. A
// function here is one the result marks, as the walk leaves out every other.
func plainJSON(vm *VM, v value.Value) (Data, bool) {
	// Anything not an object is a scalar; an array becomes an array with holes and
	// omitted values as null, and a marked function is the marker.
	id, ok := v.AsObj()
	if !ok {
		return plainScalar(vm, v)
	}
	o := &vm.Heap[id]
	if arr, isArray := o.Kind.(*object.KindArray); isArray {
		out := make([]Data, len(arr.Items))
		for i, item := range arr.Items {
			if d, ok := plainJSON(vm, item); ok {
				out[i] = d
			} else {
				out[i] = Data{Kind: DataNull}
			}
		}
		return Data{Kind: DataArray, Items: out}, true
	}
	if o.IsCallable() {
		return Data{Kind: DataFunctionMarker}, true
	}

	// Any other object becomes an object of its enumerable string-keyed properties
	// whose values are JSON.
	props := o.Props.Items.Slice()
	out := make([]DataField, 0, len(props))
	for i := range props {
		p := &props[i]
		if p.Flags&object.FlagEnumerable == 0 || IsSymbolAtom(p.Key) {
			continue
		}
		if d, ok := plainJSON(vm, p.Value()); ok {
			out = append(out, DataField{Key: vm.Strings.Text(p.Key), Value: d})
		}
	}
	return Data{Kind: DataObject, Fields: out}, true
}

// plainScalar is a non-container's JSON; false for undefined.
func plainScalar(vm *VM, v value.Value) (Data, bool) {
	switch v.Kind {
	case value.KindUndef, value.KindUninit:
		return Data{}, false
	case value.KindNull:
		return Data{Kind: DataNull}, true
	case value.KindBool:
		return Data{Kind: DataBool, Bool: v.Bool}, true
	case value.KindNum:
		return number(v.Num), true
	case value.KindStr:
		return stringData(vm, v.Str), true
	}
	return Data{Kind: DataObject}, true
}

// ---------------------------------------------------------------------------
// The result's walk
// ---------------------------------------------------------------------------

// ProgramResult crosses v, what the program returned: on the fast path when
// it can, else by the walk. A session's top level instead keeps v as its
// exports. Only a fatal error is returned; any other becomes the program's
// outcome.
func ProgramResult(vm *VM, v value.Value) error {
	if !thenable(vm, v) {
		// A session's top level returns its exports, which stay in the run.
		if vm.SessionActive && !vm.SessionExports.Ok {
			vm.SessionExports = Some(v)
			vm.ProgramOutcome = Some(OkResult(value.Undef()))
			return nil
		}
		r, err := Fast(vm, v)
		switch {
		case err != nil:
			if vm.Fatal.Ok {
				return err
			}
			vm.ProgramOutcome = Some(ErrResult(vm.ThrownValue(err)))
			return nil
		case r.Kind == FastJSON:
			d := Data{Kind: DataNull}
			if r.Data != nil {
				d = *r.Data
			}
			vm.ResultData = Some(d)
			vm.ProgramOutcome = Some(OkResult(v))
			return nil
		}
	}
	return Advance(vm, Start(vm, []value.Value{v}), nil)
}

// thenable reports whether v is a promise, or an object, not a namespace,
// with a callable then.
func thenable(vm *VM, v value.Value) bool {
	// Only an object can be thenable: a promise is, a namespace is not, and any
	// other counts when it has a callable then.
	id, ok := v.AsObj()
	if !ok {
		return false
	}
	switch vm.Heap[id].Kind.(type) {
	case *object.KindPromise:
		return true
	case *object.KindNamespace:
		return false
	}
	if vm.HasProgramGetter(id, vm.Names.Then) {
		return true
	}
	return vm.IsCallable(vm.GetObj(id, vm.Names.Then))
}

// Start makes a walk over roots as a heap object.
func Start(vm *VM, roots []value.Value) value.Id {
	c := &Cross{
		Roots:   roots,
		Crossed: make([]value.Value, 0, len(roots)),
	}
	return vm.Alloc(object.NewObj(nil, &object.KindCross{Data: &object.Payload{Data: c}}))
}

// crossOf returns the walk id holds, if it holds one.
func crossOf(vm *VM, id value.Id) (*Cross, bool) {
	// The id must be inside the heap and hold a walk.
	if int(id) >= len(vm.Heap) {
		return nil, false
	}
	k, ok := vm.Heap[id].Kind.(*object.KindCross)
	if !ok || k.Data == nil {
		return nil, false
	}
	c, ok := k.Data.Data.(*Cross)
	return c, ok && c != nil
}

// Advance runs the walk id from its start (resumed nil) or with the outcome
// of what it awaited, until it awaits again or ends, and hands its outcome
// to the run as ResultData and ProgramOutcome. At a program toJSON or getter
// it enters a native frame that calls it and runs the rest of the walk (see
// CrossFrameStep). A waiting host call (see WaitAsync) resumes here too, by
// the same reaction. Only a fatal error is returned.
func Advance(vm *VM, id value.Id, resumed *Result) error {
	// When resuming a host wait, which keeps its state in an array, continue it.
	// Otherwise run the walk.
	if resumed != nil && int(id) < len(vm.Heap) {
		if _, isArray := vm.Heap[id].Kind.(*object.KindArray); isArray {
			return resumeWait(vm, id, *resumed)
		}
	}
	resume := crossResume{kind: resumeStart}
	if resumed != nil {
		resume = crossResume{kind: resumeSettled, outcome: *resumed}
	}
	w, err := walk(vm, id, resume)
	if err != nil {
		return err
	}
	switch w.kind {
	case walkedAwait:
		wait(vm, id, w.awaited)
		return nil
	case walkedCall:
		mark := len(vm.Stack)
		r := enterCrossFrame(vm, id, crossPhaseCall, w.call)
		vm.Stack = vm.Stack[:mark]
		return r.Err()
	}
	finish(vm, w)
	return nil
}

// resumeKind is how a run of the walk starts.
type resumeKind uint8

const (
	// resumeStart runs from where the walk is.
	resumeStart resumeKind = iota
	// resumeSettled runs with the outcome of what it awaited.
	resumeSettled
	// resumeCalled runs with what a toJSON or getter it called returned.
	resumeCalled
)

// crossResume is how a run of the walk starts, and with what.
type crossResume struct {
	kind    resumeKind
	outcome Result
}

// walkedKind is how far a run of the walk got.
type walkedKind uint8

const (
	// walkedAwait awaits a value.
	walkedAwait walkedKind = iota
	// walkedCall calls a toJSON or getter.
	walkedCall
	// walkedDone ended, with the result crossed or an error.
	walkedDone
)

// walked is how far a run of the walk got: the value it awaits, the call it
// makes (function, receiver, key), or its end: the roots' JSON, or failure.
type walked struct {
	kind    walkedKind
	awaited value.Value
	call    [3]value.Value
	crossed []*Data
	failed  bool
	err     value.Value
}

// walk runs the walk id until it awaits, calls, or ends; only a fatal error
// is returned as an error. The walk leaves the heap once it ends.
func walk(vm *VM, id value.Id, resume crossResume) (walked, error) {
	// The id must hold a walk that is not already running.
	c, ok := crossOf(vm, id)
	if !ok {
		return walked{}, throwErr(vm.TypeError(notRunningMessage))
	}

	// The walk is not running while a run of it is in progress.
	saved := vm.Heap[id].Kind
	vm.Heap[id].Kind = &object.KindOrdinary{}
	var (
		p   pause
		err error
	)
	if resume.kind == resumeSettled && resume.outcome.Threw {
		err = throwErr(resume.outcome.Value)
	} else {
		p, err = stepCross(vm, c, resume)
	}
	switch {
	case err != nil:
		if vm.Fatal.Ok {
			return walked{}, err
		}
		return walked{kind: walkedDone, failed: true, err: vm.ThrownValue(err)}, nil
	case p.kind == pauseAwait:
		vm.Heap[id].Kind = saved
		return walked{kind: walkedAwait, awaited: p.awaited}, nil
	case p.kind == pauseCall:
		vm.Heap[id].Kind = saved
		return walked{kind: walkedCall, call: p.call}, nil
	}
	crossed := make([]*Data, len(c.Crossed))
	for i, v := range c.Crossed {
		if d, ok := plainJSON(vm, v); ok {
			crossed[i] = &d
		}
	}
	return walked{kind: walkedDone, crossed: crossed}, nil
}

// wait resumes the walk id once awaited settles.
func wait(vm *VM, id value.Id, awaited value.Value) {
	vm.PerformThen(vm.PromiseResolve(awaited), CrossReaction(id))
}

// The slots of the walk's native frame: the walk, the call it makes
// (function, receiver, key), and where the frame is.
const (
	crossSlotCross = 0
	crossSlotFn    = 1
	crossSlotThis  = 2
	crossSlotKey   = 3
	crossSlotPhase = 4
)

// Where the walk's frame is: about to make the call in its slots, or
// waiting for the call it made.
const (
	crossPhaseCall   = 0
	crossPhaseCalled = 2
)

// enterCrossFrame runs a native frame that runs the walk id from phase.
func enterCrossFrame(vm *VM, id value.Id, phase int, call [3]value.Value) Result {
	slots := []value.Value{
		crossSlotCross: value.ObjVal(id),
		crossSlotFn:    call[0],
		crossSlotThis:  call[1],
		crossSlotKey:   call[2],
		crossSlotPhase: value.NumVal(float64(phase)),
	}
	return vm.EnterNativeWith(NativeOpCallbacks, SubCross, value.Undef(), value.Undef(), slots)
}

// CrossFrameStep is the step of the walk's native frame: it calls the
// program toJSONs and getters the walk meets as bytecode calls them, and
// hands each result back to the walk. A walk that awaits leaves the rest to
// a job (see CrossReaction).
func CrossFrameStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	// Find the walk the frame runs, and its phase.
	id, ok := fr.Get(vm, crossSlotCross).AsObj()
	if !ok {
		return DoneStep(value.Undef()), nil
	}
	phase := fr.Index(vm, crossSlotPhase)

	// Work out how this run of the walk starts from the input and phase; a start
	// in the call phase makes the call at once.
	var resume crossResume
	switch {
	case in.Kind == InputStart && phase == crossPhaseCall:
		return callCrossFn(vm, fr)
	case in.Kind == InputStart:
		resume = crossResume{kind: resumeStart}
	case in.Kind == InputReturned && phase == crossPhaseCalled:
		resume = crossResume{kind: resumeCalled, outcome: OkResult(in.Value)}
	case in.Kind == InputThrew:
		resume = crossResume{kind: resumeSettled, outcome: ErrResult(in.Value)}
	default:
		resume = crossResume{kind: resumeSettled, outcome: OkResult(in.Value)}
	}

	// Run the walk and then make its call, await its promise, or hand over its
	// outcome.
	w, err := walk(vm, id, resume)
	if err != nil {
		return NativeStep{}, err
	}
	switch w.kind {
	case walkedCall:
		fr.Set(vm, crossSlotFn, w.call[0])
		fr.Set(vm, crossSlotThis, w.call[1])
		fr.Set(vm, crossSlotKey, w.call[2])
		return callCrossFn(vm, fr)
	case walkedAwait:
		wait(vm, id, w.awaited)
	default:
		finish(vm, w)
	}
	return DoneStep(value.Undef()), nil
}

// callCrossFn makes the call in the frame's slots; what it throws comes
// back to the frame. A getter, whose key slot is Uninit, gets no arguments.
func callCrossFn(vm *VM, fr Frame) (NativeStep, error) {
	fr.SetIndex(vm, crossSlotPhase, crossPhaseCalled)
	f, this, key := fr.Get(vm, crossSlotFn), fr.Get(vm, crossSlotThis), fr.Get(vm, crossSlotKey)
	if key.Kind == value.KindUninit {
		return fr.CallSlots(vm, f, this)
	}
	return fr.CallSlots(vm, f, this, key)
}

// finish hands an ended walk's outcome to the run.
func finish(vm *VM, w walked) {
	// A failed walk gives its error as the outcome; otherwise the last root's
	// JSON, or null, is the result.
	if w.failed {
		vm.ProgramOutcome = Some(ErrResult(w.err))
		return
	}
	d := Data{Kind: DataNull}
	if n := len(w.crossed); n > 0 && w.crossed[n-1] != nil {
		d = *w.crossed[n-1]
	}
	vm.ResultData = Some(d)
	vm.ProgramOutcome = Some(OkResult(value.Undef()))
}

// actKind is what a step of the walk does next.
type actKind uint8

const (
	// actRoot is the loop over the roots, at its condition.
	actRoot actKind = iota
	// actRead has the innermost visit read holder[key].
	actRead
	// actGot has the innermost visit's value read.
	actGot
	// actValue has the innermost visit's value past the promise check.
	actValue
	// actClassify has the innermost visit's value past its toJSON.
	actClassify
	// actReturn has the innermost visit return its value.
	actReturn
)

// act is a step of the walk and its value.
type act struct {
	kind actKind
	v    value.Value
}

// pauseKind is where a run of the walk stopped.
type pauseKind uint8

const (
	// pauseAwait awaits a promise.
	pauseAwait pauseKind = iota
	// pauseCall calls a toJSON or getter and goes on with what it returns.
	pauseCall
	// pauseDone has every root crossed.
	pauseDone
)

// pause is where a run of the walk stopped.
type pause struct {
	kind    pauseKind
	awaited value.Value
	call    [3]value.Value
}

// stepCross runs the walk c until it pauses.
func stepCross(vm *VM, c *Cross, resume crossResume) (pause, error) {
	switch resume.kind {
	case resumeCalled:
		if c.Waiting == WaitingGetter {
			c.Waiting = WaitingNo
			return runCross(vm, c, act{kind: actGot, v: resume.outcome.Value}, false)
		}
		return runCross(vm, c, act{kind: actClassify, v: resume.outcome.Value}, false)
	case resumeSettled:
		v := resume.outcome.Value
		switch c.Waiting {
		case WaitingRoot:
			c.Waiting = WaitingNo
			c.Roots[len(c.Crossed)] = v
			return runCross(vm, c, act{kind: actRoot}, true)
		case WaitingValue:
			c.Waiting = WaitingNo
			// The walk's next(v), then each enclosing visit loops back and
			// calls its inner next.
			vm.Fuel(NativeFuel)
			for i := 1; i < len(c.Stack); i++ {
				vm.Fuel(1)
				vm.Fuel(NativeFuel)
			}
			c.Owed = true
			return runCross(vm, c, act{kind: actValue, v: v}, false)
		}
	}
	return runCross(vm, c, act{kind: actRoot}, false)
}

// top returns the innermost visit.
func (c *Cross) top() *Visit { return &c.Stack[len(c.Stack)-1] }

// payOwed spends the back-edge a resumed walk owes.
func (c *Cross) payOwed(vm *VM) {
	if c.Owed {
		c.Owed = false
		vm.Fuel(1)
	}
}

// runCross runs the walk c from a until it pauses.
func runCross(vm *VM, c *Cross, a act, rootAwaited bool) (pause, error) {
	for {
		var err error
		switch a.kind {
		case actRoot:
			at := len(c.Crossed)
			if at == len(c.Roots) {
				return pause{kind: pauseDone}, nil
			}
			root := c.Roots[at]
			if !rootAwaited && thenable(vm, root) {
				c.Waiting = WaitingRoot
				return pause{kind: pauseAwait, awaited: root}, nil
			}
			if vm.SessionActive && !vm.SessionExports.Ok {
				vm.SessionExports = Some(root)
				c.Crossed = append(c.Crossed, value.Undef())
				return pause{kind: pauseDone}, nil
			}
			rootAwaited = false
			// The visitor, the root visit, and its first next.
			vm.Fuel(1)
			holder := vm.NewObject()
			vm.Define(holder, vm.Strings.InternStatic(""), root)
			vm.Fuel(1)
			c.Stack = append(c.Stack, Visit{Holder: value.ObjVal(holder), Key: vm.StaticStr("")})
			vm.Fuel(NativeFuel)
			a = act{kind: actRead}
		case actRead:
			top := c.top()
			if int(top.Depth) > vm.MaxValueDepth {
				return pause{}, throwErr(vm.RangeError(fmt.Sprintf("Value exceeds the maximum depth of %d.", vm.MaxValueDepth)))
			}
			holder, key := top.Holder, top.Key
			outer := vm.OpAccess
			vm.OpAccess = true
			r := vm.GetElem(holder, key)
			vm.OpAccess = outer
			g := vm.takeGetterHit()
			if r.Threw {
				return pause{}, throwErr(r.Value)
			}
			if g.Ok {
				c.Waiting = WaitingGetter
				return pause{kind: pauseCall, call: [3]value.Value{g.Val, holder, value.Uninit()}}, nil
			}
			a = act{kind: actGot, v: r.Value}
		case actGot:
			if _, isPromise := vm.AsPromise(a.v); isPromise {
				c.payOwed(vm)
				c.Waiting = WaitingValue
				return pause{kind: pauseAwait, awaited: a.v}, nil
			}
			a.kind = actValue
		case actValue:
			if a.v.Kind == value.KindObj || a.v.Kind == value.KindBig {
				r := vm.GetCallingValue(a.v, vm.Names.ToJSON)
				if r.Threw {
					return pause{}, throwErr(r.Value)
				}
				if vm.IsCallable(r.Value) {
					return pause{kind: pauseCall, call: [3]value.Value{r.Value, a.v, c.top().Key}}, nil
				}
			}
			a.kind = actClassify
		case actClassify:
			a, err = classifyAct(vm, c, a.v)
		case actReturn:
			c.Stack = c.Stack[:len(c.Stack)-1]
			if len(c.Stack) > 0 {
				a, err = returned(vm, c, a.v)
				break
			}
			c.payOwed(vm)
			c.Crossed = append(c.Crossed, a.v)
			// The loop over the roots.
			vm.Fuel(1)
			a = act{kind: actRoot}
		}
		if err != nil {
			return pause{}, err
		}
	}
}

// classifyAct is what the innermost visit does with v past its toJSON.
func classifyAct(vm *VM, c *Cross, v value.Value) (act, error) {
	// Classify the value; a primitive or special value returns at once, and a
	// container is entered with its children.
	cls, err := classify(vm, v, c.Ancestors)
	if err != nil {
		return act{}, err
	}
	switch cls {
	case classUndefined:
		return act{kind: actReturn, v: value.Undef()}, nil
	case classData:
		return act{kind: actReturn, v: v}, nil
	case classNull:
		return act{kind: actReturn, v: value.Null()}, nil
	case classSpecial:
		s, err := special(vm, v)
		if err != nil {
			return act{}, err
		}
		return act{kind: actReturn, v: s}, nil
	}
	target := v
	if cls == classSet {
		target = value.ObjVal(vm.NewArray(containerItems(vm, v.Obj)))
	}
	c.Ancestors = append(c.Ancestors, target)
	return enter(vm, c, target)
}

// enter starts the innermost visit's loop over target's children.
func enter(vm *VM, c *Cross, target value.Value) (act, error) {
	// An array loops over its length and anything else over its names; each starts
	// with an output container and returns at once when it has no children.
	if vm.IsArray(target) {
		out := vm.NewArray(nil)
		r := vm.Get(target, vm.Names.Length)
		if r.Threw {
			return act{}, throwErr(r.Value)
		}
		var n uint32
		if r.Value.Kind == value.KindNum && r.Value.Num > 0 {
			n = uint32(min(r.Value.Num, math.MaxUint32))
		}
		c.top().Step = Step{Kind: StepArray, Target: target, Out: out, Len: n}
		if n > 0 {
			return child(vm, c), nil
		}
		return doneVisit(c), nil
	}
	out := vm.Alloc(object.NewObj(nil, &object.KindOrdinary{}))
	names := jsonNames(vm, target)
	c.top().Step = Step{Kind: StepObject, Target: target, Out: out, Names: names}
	if len(names) > 0 {
		return child(vm, c), nil
	}
	return doneVisit(c), nil
}

// child opens the visit of the child at the innermost visit's index.
func child(vm *VM, c *Cross) act {
	// Find the holder and key of the child at the visit's index; an unopened visit
	// returns undefined.
	top := c.top()
	var holder, key value.Value
	switch top.Step.Kind {
	case StepArray:
		vm.Fuel(NativeFuel)
		holder, key = top.Step.Target, vm.AllocStr(strconv.FormatUint(uint64(top.Step.Index), 10))
	case StepObject:
		holder, key = top.Step.Target, top.Step.Names[top.Step.Index]
	default:
		return act{kind: actReturn, v: value.Undef()}
	}

	// Charge the fuel the child's visit costs, then push the visit and read it.
	depth := top.Depth + 1
	vm.Fuel(1)
	vm.Fuel(NativeFuel)
	vm.Fuel(NativeFuel)
	c.Stack = append(c.Stack, Visit{Holder: holder, Key: key, Depth: depth})
	return act{kind: actRead}
}

// doneVisit ends the innermost visit's loop: it returns what it built.
func doneVisit(c *Cross) act {
	c.Ancestors = c.Ancestors[:len(c.Ancestors)-1]
	if s := c.top().Step; s.Kind != StepStart {
		return act{kind: actReturn, v: value.ObjVal(s.Out)}
	}
	return act{kind: actReturn, v: value.Undef()}
}

// returned writes v, what the innermost visit's child returned, into the
// visit's output, then takes the loop's back-edge.
func returned(vm *VM, c *Cross, v value.Value) (act, error) {
	// Write the child's result into the output array or object and advance the
	// index, then read the next child or end the visit.
	s := &c.top().Step
	more := false
	switch s.Kind {
	case StepArray:
		if v.Kind == value.KindUndef {
			v = value.Null()
		}
		if arr, ok := vm.Heap[s.Out].Kind.(*object.KindArray); ok {
			at := int(s.Index)
			for len(arr.Items) < at {
				arr.Items = append(arr.Items, value.Null())
			}
			arr.Items = append(arr.Items[:at], v)
			vm.markContained(v)
		}
		s.Index++
		more = s.Index < s.Len
	case StepObject:
		if v.Kind != value.KindUndef {
			vm.Fuel(NativeFuel)
			name, err := vm.ToString(s.Names[s.Index])
			if err != nil {
				return act{}, err
			}
			vm.Define(s.Out, vm.Strings.Intern(name), v)
		}
		s.Index++
		more = int(s.Index) < len(s.Names)
	}
	vm.Fuel(1)
	if more {
		return child(vm, c), nil
	}
	return doneVisit(c), nil
}

// class is how the walk treats a value past its toJSON.
type class uint8

const (
	classUndefined class = iota
	classData
	classNull
	classSpecial
	classSet
	classObject
)

// classify classes v at the boundary, failing for a BigInt or a circular
// value.
func classify(vm *VM, v value.Value, ancestors []value.Value) (class, error) {
	// Primitives class by kind with non-finite numbers as null; a symbol is
	// special and a BigInt fails.
	switch v.Kind {
	case value.KindUndef, value.KindUninit:
		return classUndefined, nil
	case value.KindNum:
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			return classNull, nil
		}
		return classData, nil
	case value.KindNull, value.KindStr, value.KindBool:
		return classData, nil
	case value.KindSym:
		return classSpecial, nil
	case value.KindBig:
		return 0, throwErr(vm.TypeError(bigIntJSONMessage))
	}
	id := v.Obj
	if vm.Heap[id].IsCallable() {
		// A function the result marks is kept, and plainJSON marks it.
		if vm.TranslateFunctions == TranslateFunctionsMarker {
			return classData, nil
		}
		return classUndefined, nil
	}
	switch vm.Heap[id].Kind.(type) {
	case *object.KindBytes:
		if r := exoticJSON(vm, v); r.Threw {
			return 0, throwErr(r.Value)
		}
		return classSpecial, nil
	case *object.KindSearchParams, *object.KindHeaders:
		return classSpecial, nil
	}
	for _, a := range ancestors {
		if a.Kind == value.KindObj && a.Obj == id {
			return 0, throwErr(vm.TypeError(circularMessage))
		}
	}
	if _, isSet := vm.Heap[id].Kind.(*object.KindSet); isSet {
		return classSet, nil
	}
	return classObject, nil
}

// special is the JSON value of a symbol or standard-library object: a
// URLSearchParams' or Headers' own, else an empty object.
func special(vm *VM, v value.Value) (value.Value, error) {
	if id, ok := v.AsObj(); ok {
		switch vm.Heap[id].Kind.(type) {
		case *object.KindSearchParams, *object.KindHeaders:
			r := exoticJSON(vm, v)
			if r.Threw {
				return value.Undef(), throwErr(r.Value)
			}
			return r.Value, nil
		}
	}
	return value.ObjVal(vm.NewObject()), nil
}

// jsonNames are the keys the walk visits: an error's name and message
// first, then the own keys but __proto__.
func jsonNames(vm *VM, target value.Value) []value.Value {
	// An error's name and message lead; every other own key follows, except
	// __proto__.
	id, ok := target.AsObj()
	if !ok {
		return nil
	}
	_, isError := vm.Heap[id].Kind.(*object.KindError)
	nk, mk := vm.Names.Name, vm.Names.Message
	var out []value.Value
	if isError {
		out = append(out, vm.AtomVal(nk), vm.AtomVal(mk))
	}
	for _, k := range vm.OwnKeys(id) {
		if (isError && (k == nk || k == mk)) || vm.Strings.Text(k) == "__proto__" {
			continue
		}
		out = append(out, vm.AtomVal(k))
	}
	return out
}

// Values returns the values a walk holds, for reachability and snapshots.
func Values(c *Cross) []value.Value {
	// Gather every value the walk keeps alive: roots, crossed values, ancestors,
	// and each visit's holder, key and output.
	out := make([]value.Value, 0, len(c.Roots)+len(c.Crossed)+len(c.Ancestors)+4*len(c.Stack))
	out = append(out, c.Roots...)
	out = append(out, c.Crossed...)
	out = append(out, c.Ancestors...)
	for _, v := range c.Stack {
		out = append(out, v.Holder, v.Key)
		switch v.Step.Kind {
		case StepArray:
			out = append(out, v.Step.Target, value.ObjVal(v.Step.Out))
		case StepObject:
			out = append(out, v.Step.Target, value.ObjVal(v.Step.Out))
			out = append(out, v.Step.Names...)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Host-call arguments
// ---------------------------------------------------------------------------

// Uncrossed reports whether key is an error property a copy for the host
// leaves on a program's error.
func Uncrossed(key string) bool {
	switch key {
	case "stack", "message", "constructor", "toString", "__proto__":
		return true
	}
	return false
}

// HostErrorName is the name a program's error id, named name, has as the
// host's copy: its own name, or the name of an error type the host has, or
// Error.
func HostErrorName(vm *VM, id value.Id, name string) string {
	if vm.HasOwn(id, vm.Names.Name) {
		return name
	}
	switch name {
	case "TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError", "AggregateError":
		return name
	}
	return "Error"
}

// Opaque reports whether a copy for the host refuses objects of kind: the
// interpreter's machinery, which is not data.
func Opaque(kind object.Kind) bool {
	switch kind.(type) {
	case *object.KindNamespace, *object.KindPromise, *object.KindGenerator, *object.KindAsyncGenerator,
		*object.KindArrayIter, *object.KindMapIter, *object.KindStrIter, *object.KindListIter,
		*object.KindExoticIter, *object.KindIterHelper, *object.KindAsyncFromSync,
		*object.KindResolvers, *object.KindCombinator, *object.KindCross:
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Waiting host calls
// ---------------------------------------------------------------------------

// The state of an asynchronous wait, an array no program sees.
const (
	waitStatePromises = 0
	waitStateIndex    = 1
	waitStateCallee   = 2
	waitStateArgs     = 3
	waitStatePromise  = 4
)

// WaitAsync waits, for an async host call whose promise p the caller
// already holds, on each of promises in turn, then calls callee again with
// args: p takes on what that call gives, or the reason a promise rejected
// with. Each resumption is a job (see CrossReaction).
func WaitAsync(vm *VM, promises []value.Value, callee value.Value, args []value.Value, p value.Id) {
	if len(promises) == 0 {
		return
	}
	first := promises[0]
	state := vm.NewArray([]value.Value{
		waitStatePromises: value.ObjVal(vm.NewArray(promises)),
		waitStateIndex:    value.NumVal(0),
		waitStateCallee:   callee,
		waitStateArgs:     value.ObjVal(vm.NewArray(args)),
		waitStatePromise:  value.ObjVal(p),
	})
	awaitFor(vm, state, first)
}

// awaitFor resumes the wait state once v settles.
func awaitFor(vm *VM, state value.Id, v value.Value) {
	vm.PerformThen(vm.PromiseResolve(v), CrossReaction(state))
}

// resumeWait goes on with an asynchronous wait once the promise it awaited
// settled with outcome.
func resumeWait(vm *VM, state value.Id, outcome Result) error {
	// Read the wait state, find the promise it settles and the next index,
	// rejecting at once if the awaited promise rejected.
	item := func(i int) value.Value {
		if arr, ok := vm.Heap[state].Kind.(*object.KindArray); ok && i < len(arr.Items) {
			return arr.Items[i]
		}
		return value.Undef()
	}
	p, ok := item(waitStatePromise).AsObj()
	if !ok {
		return nil
	}
	if outcome.Threw {
		vm.Reject(p, outcome.Value)
		return nil
	}
	next := 0
	if n := item(waitStateIndex); n.Kind == value.KindNum {
		next = int(n.Num) + 1
	}

	// The wait loop's back-edge.
	vm.Fuel(1)
	if promises := list(vm, item(waitStatePromises)); next < len(promises) {
		if arr, ok := vm.Heap[state].Kind.(*object.KindArray); ok {
			arr.Items[waitStateIndex] = value.NumVal(float64(next))
		}
		awaitFor(vm, state, promises[next])
		return nil
	}
	callee, args := item(waitStateCallee), list(vm, item(waitStateArgs))
	var r Result
	if ns, isObj := callee.AsObj(); isObj && vm.IsNamespace(ns) && vm.CallNamespace != nil {
		// A namespace function is called through its namespace, which costs
		// nothing.
		r = vm.CallNamespace(vm, ns, args, callee)
	} else {
		r = vm.Call(callee, args)
		vm.Fuel(NativeFuel)
	}
	switch {
	case !r.Threw:
		vm.ResolvePromise(p, r.Value)
	case vm.Fatal.Ok:
		return throwErr(r.Value)
	default:
		vm.Reject(p, r.Value)
	}
	return nil
}

// list returns a copy of an array's items, or nil for anything else.
func list(vm *VM, v value.Value) []value.Value {
	id, ok := v.AsObj()
	if !ok {
		return nil
	}
	if arr, ok := vm.Heap[id].Kind.(*object.KindArray); ok {
		return append([]value.Value(nil), arr.Items...)
	}
	return nil
}

// The slots of a synchronous wait: the promises, the function and its
// arguments, the promise it waits for now, the coroutine its frames park
// as, and where it is.
const (
	waitSlotPromises  = 0
	waitSlotCallee    = 1
	waitSlotArgs      = 2
	waitSlotIndex     = 3
	waitSlotCoroutine = 4
	waitSlotPhase     = 5
)

// Where a synchronous wait is: parked for a promise, or calling its
// function again.
const (
	waitPhaseParked   = 1
	waitPhaseRecalled = 2
)

// WaitSync waits, for a synchronous host call, on each of promises in turn
// where the call is, as an await there would, parking the frames up to the
// nearest async function, then calls callee again with args; they go on
// with what it returns. As EnterNativeWith does, the result is also left on
// the stack. A call that cannot park fails.
func WaitSync(vm *VM, promises []value.Value, callee value.Value, args []value.Value) Result {
	slots := []value.Value{
		waitSlotPromises:  value.ObjVal(vm.NewArray(promises)),
		waitSlotCallee:    callee,
		waitSlotArgs:      value.ObjVal(vm.NewArray(args)),
		waitSlotIndex:     value.NumVal(0),
		waitSlotCoroutine: value.NumVal(0),
		waitSlotPhase:     value.NumVal(0),
	}
	return vm.EnterNativeWith(NativeOpCallbacks, SubHostWait, value.Undef(), value.Undef(), slots)
}

// cantWait is the error of a call that cannot wait for its arguments.
func cantWait(vm *VM, callee value.Value) value.Value {
	name := "function"
	if id, ok := callee.AsObj(); ok {
		if n := vm.Peek(id, vm.Names.Name); n.Kind == value.KindStr && vm.Text(n.Str) != "" {
			name = vm.Text(n.Str)
		}
	}
	return vm.ErrorVal("InvalidDataError", fmt.Sprintf(cantWaitFormat, name))
}

// WaitStep is the step of a synchronous wait (see WaitSync).
func WaitStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	// On start, find a coroutine to park as and park for the first promise; a
	// throw fails; otherwise go on to the next promise or the call.
	phase := fr.Index(vm, waitSlotPhase)
	switch {
	case in.Kind == InputStart:
		c, ok := uint32(0), false
		if vm.Parkable != nil {
			c, ok = vm.Parkable(vm)
		}
		if !ok {
			return NativeStep{}, throwErr(cantWait(vm, fr.Get(vm, waitSlotCallee)))
		}
		fr.SetIndex(vm, waitSlotCoroutine, int(c))
		return parkFor(vm, fr, 0)
	case in.Kind == InputThrew:
		return NativeStep{}, throwErr(in.Value)
	case phase != waitPhaseParked:
		return DoneStep(in.Value), nil
	}
	next := fr.Index(vm, waitSlotIndex) + 1

	// The wait loop's back-edge.
	vm.Fuel(1)
	if next < len(list(vm, fr.Get(vm, waitSlotPromises))) {
		return parkFor(vm, fr, next)
	}
	fr.SetIndex(vm, waitSlotPhase, waitPhaseRecalled)
	return fr.CallSlots(vm, fr.Get(vm, waitSlotCallee), value.Undef(), list(vm, fr.Get(vm, waitSlotArgs))...)
}

// parkFor awaits the promise at index, parking the frames up to the nearest
// async function as an await does; what it settles with comes back to this
// frame.
func parkFor(vm *VM, fr Frame, index int) (NativeStep, error) {
	// Find the promise at the index, record where the wait is, and park the frames
	// with a Park native called from this frame.
	awaited := value.Undef()
	if promises := list(vm, fr.Get(vm, waitSlotPromises)); index < len(promises) {
		awaited = promises[index]
	}
	c := uint32(fr.Index(vm, waitSlotCoroutine))
	fr.SetIndex(vm, waitSlotIndex, index)
	fr.SetIndex(vm, waitSlotPhase, waitPhaseParked)
	vm.AwaitValue(awaited, c)
	park := vm.NewNative(Park, value.NumVal(float64(c)), vm.Strings.InternStatic(""), 0)
	return fr.CallSlots(vm, value.ObjVal(park), value.Undef())
}

// Park asks the interpreter to park the frames of a waiting host call as
// the coroutine in callee's data, and costs nothing.
func Park(vm *VM, _ value.Value, _ []value.Value, callee value.Id) Result {
	if k, ok := vm.Heap[callee].Kind.(*object.KindNative); ok && k.Data.Kind == value.KindNum {
		vm.Park = true
		vm.ParkCoroutine = uint32(k.Data.Num)
	}
	return OkResult(value.Undef())
}
