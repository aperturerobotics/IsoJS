package host

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// VM is the state of one IsoJS virtual machine.
type VM struct {
	// Host is the host side state.
	Host *RunHost
	// Limits are the limits the run is bound by.
	Limits Limits
	// Atoms is the string table.
	Atoms *Strings
	// Names holds the pre-interned well known property atoms.
	Names Names
	// Realm holds the intrinsic objects.
	Realm Realm

	// Heap holds the objects by id.
	Heap []Obj
	// BigInts holds the BigInt values.
	BigInts []BigNum
	// Cells are the variable cells captured by closures.
	Cells []Value
	// Stack is the value stack shared by all frames.
	Stack []Value
	// Frames is the call stack.
	Frames []Frame
	// Coroutines are the async functions and generators that can suspend.
	Coroutines []Coroutine
	// Globals maps global names to their values.
	Globals map[Atom]Value
	// Jobs is the pending job queue.
	Jobs []Job
	// Natives are the registered native functions.
	Natives []SnapshotNative
	// Logs holds the console output lines.
	Logs []string
	// Fatal is the failure that stopped the run, if any.
	Fatal *Diagnostic
	// CurrentCallee is the native function object being called, or NoID.
	CurrentCallee ID
	// Steps is the number of instructions executed.
	Steps uint64

	// Protos holds the loaded function prototypes; Protos[0] is the program body.
	Protos []*FuncProto
	// Code is the main program's source; FileName names it in stacks and
	// LineOffset counts wrapper lines before it.
	Code string
	// FileName names the main program in stack traces.
	FileName string
	// LineOffset counts the wrapper lines before the program source.
	LineOffset uint32
	// Loaded holds the sources of loaded modules; source n is Loaded[n-1].
	Loaded []ModuleSource
	// ProgramSpan limits which offsets of Code are the program's own lines;
	// nil means all of them.
	ProgramSpan *TextSpan
	// LastThrown records the value the run last saw thrown and where.
	LastThrown *Thrown
	// Pinned holds values the host keeps alive.
	Pinned []Value

	// HeapMeter measures heap growth against the limit; nil when the limit is off.
	HeapMeter *HeapMeter
	// LogBytes is the size of the lines logged.
	LogBytes uint64
	// LogDropped is the number of lines dropped for exceeding the output limit.
	LogDropped int
	// HeapBytes is the heap size measured last.
	HeapBytes uint64
	// BaseHeapLen is the heap length of the fresh runtime.
	BaseHeapLen int
	// BaseStrings is the string table length of the fresh runtime.
	BaseStrings int
	// BaseAtoms is the atom count of the fresh runtime.
	BaseAtoms int
	// LazyBuiltins are the objects whose standard built-ins are installed on demand.
	LazyBuiltins []ID
	// StopRequested asks the run to stop at its next check.
	StopRequested bool
	// Finished marks a run that has its outcome.
	Finished bool
	// Replaying marks a run replaying a saved state, which does not measure at waits.
	Replaying bool

	// Invoke runs a bytecode closure; Call fails for closures when it is nil.
	Invoke func(vm *VM, callee ID, this Value, args []Value) (Value, error)
	// Resume continues a coroutine an awaited promise settled.
	Resume func(vm *VM, coroutine uint32, state PromiseState, v Value) error
}

// NewVM returns a VM with its realm set up. A nil host or atom table gets a
// fresh default.
func NewVM(host *RunHost, limits Limits, atoms *Strings) *VM {
	// Default the host and string table so a fresh VM is usable standalone.
	if host == nil {
		host = BareRunHost()
	}
	if atoms == nil {
		atoms = FreshStrings()
	}
	vm := &VM{Host: host, Limits: limits, Atoms: atoms, Globals: make(map[Atom]Value), CurrentCallee: NoID}
	vm.Names = Names{
		Length:      atoms.Intern("length"),
		Name:        atoms.Intern("name"),
		Message:     atoms.Intern("message"),
		Stack:       atoms.Intern("stack"),
		Prototype:   atoms.Intern("prototype"),
		Constructor: atoms.Intern("constructor"),
		Then:        atoms.Intern("then"),
	}
	vm.setupRealm()

	// What setup made is the fresh runtime's, which heap measurement skips.
	vm.FileName = DefaultFileName
	vm.BaseHeapLen = len(vm.Heap)
	vm.BaseStrings = atoms.Len()
	vm.BaseAtoms = atoms.AtomCount()
	return vm
}

// setupRealm allocates the intrinsic prototypes and the global object.
func (vm *VM) setupRealm() {
	// Allocate the core prototypes.
	r := &vm.Realm
	r.ObjectProto = vm.Alloc(NewObj(KindOrdinary, NoID))
	r.FunctionProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.ArrayProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.PromiseProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.ErrorProto = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))
	r.Global = vm.Alloc(NewObj(KindOrdinary, r.ObjectProto))

	// Each prototype names its error and starts with an empty message.
	hidden := PropWritable | PropConfigurable
	vm.DefineProp(r.ErrorProto, vm.Names.Name, vm.NewString("Error"), hidden)
	vm.DefineProp(r.ErrorProto, vm.Names.Message, vm.NewString(""), hidden)
	r.ErrorProtos = make(map[string]ID, len(nativeErrorNames)+1)
	r.ErrorProtos["Error"] = r.ErrorProto
	for _, name := range nativeErrorNames {
		p := vm.Alloc(NewObj(KindOrdinary, r.ErrorProto))
		vm.DefineProp(p, vm.Names.Name, vm.NewString(name), hidden)
		vm.DefineProp(p, vm.Names.Message, vm.NewString(""), hidden)
		r.ErrorProtos[name] = p
	}
}

// Alloc adds an object to the heap and returns its id.
func (vm *VM) Alloc(o Obj) ID {
	vm.Heap = append(vm.Heap, o)
	return ID(len(vm.Heap) - 1)
}

// GetObj returns the object id, or nil when id is not allocated.
func (vm *VM) GetObj(id ID) *Obj {
	if int64(id) >= int64(len(vm.Heap)) {
		return nil
	}
	return &vm.Heap[id]
}

// SetObj replaces the object id.
func (vm *VM) SetObj(id ID, o Obj) {
	if int64(id) < int64(len(vm.Heap)) {
		vm.Heap[id] = o
	}
}

// NewString stores text and returns a string value for it.
func (vm *VM) NewString(text string) Value { return StrValue(vm.Atoms.Alloc(text)) }

// Text returns the text of a string value, or "" for any other value.
func (vm *VM) Text(v Value) string {
	if id, ok := v.AsStr(); ok {
		return vm.Atoms.Get(id)
	}
	return ""
}

// NewBigInt adds n to the BigInt table and returns a value for it.
func (vm *VM) NewBigInt(n *big.Int) Value {
	vm.BigInts = append(vm.BigInts, BigNum{Int: new(big.Int).Set(n)})
	return BigValue(uint32(len(vm.BigInts) - 1))
}

// NewObject allocates an ordinary object inheriting from Object.prototype.
func (vm *VM) NewObject() ID { return vm.Alloc(NewObj(KindOrdinary, vm.Realm.ObjectProto)) }

// NewArray allocates an array holding a copy of items.
func (vm *VM) NewArray(items []Value) ID {
	o := NewObj(KindArray, vm.Realm.ArrayProto)
	o.Elems = append([]Value(nil), items...)
	return vm.Alloc(o)
}

// NewPromise allocates a pending promise.
func (vm *VM) NewPromise() ID {
	o := NewObj(KindPromise, vm.Realm.PromiseProto)
	o.Promise = &Promise{}
	return vm.Alloc(o)
}

// NewNative allocates a built-in function object.
func (vm *VM) NewNative(name string, length uint32, fn NativeFunc) ID {
	// Create the native function object and define its length.
	o := NewObj(KindNative, vm.Realm.FunctionProto)
	o.Native = &NativeFn{Name: name, Length: length, Fn: fn}
	id := vm.Alloc(o)
	vm.DefineProp(id, vm.Names.Length, NumValue(float64(length)), PropConfigurable)
	vm.DefineProp(id, vm.Names.Name, vm.NewString(name), PropConfigurable)
	return id
}

// NewError allocates an error object of the named constructor (falling back
// to Error) with message.
func (vm *VM) NewError(name, message string) ID {
	// Pick the prototype of the error class, falling back to Error.
	proto, ok := vm.Realm.ErrorProtos[name]
	if !ok {
		proto = vm.Realm.ErrorProto
	}
	id := vm.Alloc(NewObj(KindError, proto))
	vm.DefineProp(id, vm.Names.Message, vm.NewString(message), PropWritable|PropConfigurable)
	return id
}

// Throw returns a *Thrown carrying a new error of the named constructor.
func (vm *VM) Throw(name, message string) error {
	return &Thrown{Value: ObjValue(vm.NewError(name, message)), Trace: name + ": " + message}
}

// DefineProp defines or replaces the own data property key of id.
func (vm *VM) DefineProp(id ID, key Atom, v Value, flags PropFlags) {
	if o := vm.GetObj(id); o != nil {
		o.Put(key, v, flags)
	}
}

// DefineAccessor defines or replaces the own accessor property key of id.
func (vm *VM) DefineAccessor(id ID, key Atom, getter, setter Value, flags PropFlags) {
	// Ignore a missing object.
	o := vm.GetObj(id)
	if o == nil {
		return
	}
	entry := PropEntry{Key: key, Flags: flags | PropAccessor, Accessor: &Accessor{Get: getter, Set: setter}}
	if i, ok := o.Find(key); ok {
		o.Props[i] = entry
		return
	}
	o.Props = append(o.Props, entry)
}

// Lookup finds key on id or its prototype chain without running getters.
func (vm *VM) Lookup(id ID, key Atom) (PropEntry, bool) {
	// Bound the walk by the heap size so a prototype cycle cannot loop forever.
	for steps := 0; id != NoID && steps <= len(vm.Heap); steps++ {
		o := vm.GetObj(id)
		if o == nil {
			break
		}
		if p, ok := o.Own(key); ok {
			return p, true
		}
		id = o.Proto
	}
	return PropEntry{}, false
}

// Get reads key from id, running a getter with id as the receiver.
func (vm *VM) Get(id ID, key Atom) (Value, error) {
	// An absent property reads as undefined.
	p, ok := vm.Lookup(id, key)
	if !ok {
		return UndefValue(), nil
	}
	if p.Flags&PropAccessor == 0 {
		return p.Value, nil
	}
	if p.Accessor == nil || !vm.IsCallable(p.Accessor.Get) {
		return UndefValue(), nil
	}
	return vm.Call(p.Accessor.Get, ObjValue(id), nil)
}

// IsCallable reports whether v is a function.
func (vm *VM) IsCallable(v Value) bool {
	id, ok := v.AsObj()
	if !ok {
		return false
	}
	o := vm.GetObj(id)
	return o != nil && o.IsCallable()
}

// IsTruthy reports the boolean conversion of v.
func (vm *VM) IsTruthy(v Value) bool { return v.IsTruthy(vm.Atoms, vm.BigInts) }

// Call calls fn with receiver this and args.
func (vm *VM) Call(fn Value, this Value, args []Value) (Value, error) {
	for depth := 0; depth < maxBoundDepth; depth++ {
		id, ok := fn.AsObj()
		o := vm.GetObj(id)
		if !ok || o == nil || !o.IsCallable() {
			return UndefValue(), vm.Throw("TypeError", vm.FormatValue(fn)+" is not a function")
		}
		switch o.Kind {
		case KindNative:
			// Natives read their own payload through CurrentCallee.
			prev := vm.CurrentCallee
			vm.CurrentCallee = id
			defer func() { vm.CurrentCallee = prev }()
			return o.Native.Fn(vm, this, args)
		case KindBound:
			// Unwrap one bind layer and call its target.
			b := o.Bound
			this = b.This
			args = append(append([]Value(nil), b.Args...), args...)
			fn = ObjValue(b.Target)
		default:
			if vm.Invoke == nil {
				return UndefValue(), vm.Throw("TypeError", "bytecode functions cannot run in this VM")
			}
			return vm.Invoke(vm, id, this, args)
		}
	}
	return UndefValue(), vm.Throw("RangeError", "Maximum call stack size exceeded")
}

// promiseOf returns the payload of the promise id, or nil.
func (vm *VM) promiseOf(id ID) *Promise {
	if o := vm.GetObj(id); o != nil && o.Kind == KindPromise {
		return o.Promise
	}
	return nil
}

// Subscribe adds a reaction to the promise id, queueing it at once when the
// promise has already settled.
func (vm *VM) Subscribe(id ID, r Reaction) {
	// Ignore a missing promise.
	p := vm.promiseOf(id)
	if p == nil {
		return
	}
	p.Handled = true
	if p.State == PromisePending {
		p.Reactions = append(p.Reactions, r)
		return
	}
	vm.Jobs = append(vm.Jobs, Job{Reaction: r, State: p.State, Value: p.Result})
}

// settle fixes the state of a pending promise and queues its reactions.
func (vm *VM) settle(id ID, state PromiseState, v Value) {
	// Ignore a missing or already settled promise.
	p := vm.promiseOf(id)
	if p == nil || p.State != PromisePending {
		return
	}
	p.State, p.Result = state, v
	for _, r := range p.Reactions {
		vm.Jobs = append(vm.Jobs, Job{Reaction: r, State: state, Value: v})
	}
	p.Reactions = nil
}

// ResolvePromise resolves the promise id with v: adopting v's state when it
// is a promise or thenable, else fulfilling with it.
func (vm *VM) ResolvePromise(id ID, v Value) error {
	// Ignore a missing or already settled promise.
	p := vm.promiseOf(id)
	if p == nil || p.State != PromisePending {
		return nil
	}
	target, isObj := v.AsObj()
	if !isObj {
		vm.settle(id, PromiseFulfilled, v)
		return nil
	}
	if target == id {
		vm.settle(id, PromiseRejected, ObjValue(vm.NewError("TypeError", "Chaining cycle detected for promise")))
		return nil
	}

	// A native promise is adopted directly.
	if vm.promiseOf(target) != nil {
		vm.Subscribe(target, Reaction{Kind: ReactionCallback, Derived: id, Callback: func(vm *VM, s PromiseState, r Value) error {
			if s == PromiseFulfilled {
				return vm.ResolvePromise(id, r)
			}
			return vm.RejectPromise(id, r)
		}})
		return nil
	}

	// A thenable is adopted through its then method; any other object fulfills.
	then, err := vm.Get(target, vm.Names.Then)
	if err != nil {
		return vm.rejectWith(id, err)
	}
	if !vm.IsCallable(then) {
		vm.settle(id, PromiseFulfilled, v)
		return nil
	}
	resolve := vm.NewNative("", 1, func(vm *VM, _ Value, args []Value) (Value, error) {
		return UndefValue(), vm.ResolvePromise(id, argAt(args, 0))
	})
	reject := vm.NewNative("", 1, func(vm *VM, _ Value, args []Value) (Value, error) {
		return UndefValue(), vm.RejectPromise(id, argAt(args, 0))
	})
	vm.Jobs = append(vm.Jobs, Job{State: PromiseFulfilled, Reaction: Reaction{Kind: ReactionCallback, Derived: NoID,
		Callback: func(vm *VM, _ PromiseState, _ Value) error {
			if _, err := vm.Call(then, v, []Value{ObjValue(resolve), ObjValue(reject)}); err != nil {
				return vm.rejectWith(id, err)
			}
			return nil
		}}})
	return nil
}

// RejectPromise rejects the promise id with reason.
func (vm *VM) RejectPromise(id ID, reason Value) error {
	vm.settle(id, PromiseRejected, reason)
	return nil
}

// rejectWith rejects id with a thrown error, passing on any other failure.
func (vm *VM) rejectWith(id ID, err error) error {
	var thrown *Thrown
	if errors.As(err, &thrown) {
		p := vm.promiseOf(id)
		if p != nil && p.State == PromisePending {
			p.Thrown = thrown
		}
		return vm.RejectPromise(id, thrown.Value)
	}
	return err
}

// RunJobs drains the job queue, including jobs queued while it runs.
func (vm *VM) RunJobs() error {
	for len(vm.Jobs) > 0 {
		job := vm.Jobs[0]
		vm.Jobs = vm.Jobs[1:]
		if err := vm.runJob(job); err != nil {
			return err
		}
	}
	return nil
}

// runJob runs one promise reaction.
func (vm *VM) runJob(job Job) error {
	// Run the job's reaction according to its kind.
	r := job.Reaction
	switch r.Kind {
	case ReactionCallback:
		return r.Callback(vm, job.State, job.Value)
	case ReactionAwait:
		if vm.Resume == nil {
			return errors.New("no coroutine runner to resume an await")
		}
		return vm.Resume(vm, r.Coroutine, job.State, job.Value)
	}

	// A Then reaction calls its handler, or passes the settlement through.
	handler := r.OnFulfilled
	if job.State == PromiseRejected {
		handler = r.OnRejected
	}
	if !vm.IsCallable(handler) {
		if r.Derived == NoID {
			return nil
		}
		if job.State == PromiseFulfilled {
			return vm.ResolvePromise(r.Derived, job.Value)
		}
		return vm.RejectPromise(r.Derived, job.Value)
	}
	result, err := vm.Call(handler, UndefValue(), []Value{job.Value})
	if r.Derived == NoID {
		return ignoreThrown(err)
	}
	if err != nil {
		return vm.rejectWith(r.Derived, err)
	}
	return vm.ResolvePromise(r.Derived, result)
}

// RootIDs returns the objects the VM reaches directly: its intrinsics,
// globals, stacks, frames, coroutines and queued jobs.
func (vm *VM) RootIDs() []ID {
	// Collect the roots with a helper that adds the object a value refers to.
	var roots []ID
	add := func(v Value) {
		if id, ok := v.AsObj(); ok {
			roots = append(roots, id)
		}
	}

	// Add the realm intrinsics, the error prototypes and the values held by globals, cells and the stack.
	r := vm.Realm
	roots = append(roots, r.Global, r.ObjectProto, r.FunctionProto, r.ArrayProto, r.PromiseProto, r.ErrorProto)
	for _, name := range nativeErrorNames {
		if id, ok := r.ErrorProtos[name]; ok {
			roots = append(roots, id)
		}
	}
	for _, v := range vm.Globals {
		add(v)
	}
	for _, v := range vm.Cells {
		add(v)
	}
	for _, v := range vm.Stack {
		add(v)
	}

	// Add what the frames and coroutines hold.
	addFrames := func(frames []Frame) {
		for _, f := range frames {
			if f.Callee != NoID {
				roots = append(roots, f.Callee)
			}
			add(f.This)
		}
	}
	addFrames(vm.Frames)
	for _, c := range vm.Coroutines {
		if c.Promise != NoID {
			roots = append(roots, c.Promise)
		}
		if c.Saved != nil {
			addFrames(c.Saved.Frames)
			for _, v := range c.Saved.Stack {
				add(v)
			}
		}
	}

	// Add the pending jobs and return the roots.
	for _, j := range vm.Jobs {
		add(j.Value)
		add(j.Reaction.OnFulfilled)
		add(j.Reaction.OnRejected)
		if j.Reaction.Derived != NoID {
			roots = append(roots, j.Reaction.Derived)
		}
	}
	return roots
}

// FormatValue renders v the way console.log shows it.
func (vm *VM) FormatValue(v Value) string {
	var b strings.Builder
	vm.formatValue(&b, v, 0, true, map[ID]bool{})
	return b.String()
}

// formatValue writes v; top selects bare strings over quoted ones.
func (vm *VM) formatValue(b *strings.Builder, v Value, depth int, top bool, seen map[ID]bool) {
	switch v.Kind {
	case ValUndef, ValUninit:
		b.WriteString("undefined")
	case ValNull:
		b.WriteString("null")
	case ValBool:
		b.WriteString(strconv.FormatBool(v.Bool))
	case ValNum:
		b.WriteString(FormatNumber(v.Num))
	case ValStr:
		if top {
			b.WriteString(vm.Text(v))
		} else {
			b.WriteString(strconv.Quote(vm.Text(v)))
		}
	case ValSym:
		fmt.Fprintf(b, "Symbol(%s)", vm.Atoms.AtomStr(Atom(v.Ref)))
	case ValBig:
		if int(v.Ref) < len(vm.BigInts) {
			b.WriteString(vm.BigInts[v.Ref].String())
		}
		b.WriteByte('n')
	case ValObj:
		vm.formatObject(b, ID(v.Ref), depth, seen)
	}
}

// formatObject writes an object, guarding against cycles and deep nesting.
func (vm *VM) formatObject(b *strings.Builder, id ID, depth int, seen map[ID]bool) {
	// Format a missing object as a placeholder.
	o := vm.GetObj(id)
	if o == nil {
		b.WriteString("[object]")
		return
	}
	if seen[id] {
		b.WriteString("[Circular]")
		return
	}
	switch o.Kind {
	case KindFunction, KindNative, KindBound:
		name, _ := vm.Get(id, vm.Names.Name)
		if text := vm.Text(name); text != "" {
			fmt.Fprintf(b, "[Function: %s]", text)
		} else {
			b.WriteString("[Function (anonymous)]")
		}
		return
	case KindError:
		name, _ := vm.Get(id, vm.Names.Name)
		msg, _ := vm.Get(id, vm.Names.Message)
		b.WriteString(vm.Text(name))
		if m := vm.Text(msg); m != "" {
			b.WriteString(": " + m)
		}
		return
	case KindPromise:
		b.WriteString("Promise { ")
		switch o.Promise.State {
		case PromisePending:
			b.WriteString("<pending>")
		case PromiseRejected:
			b.WriteString("<rejected> ")
			vm.formatValue(b, o.Promise.Result, depth+1, false, seen)
		default:
			vm.formatValue(b, o.Promise.Result, depth+1, false, seen)
		}
		b.WriteString(" }")
		return
	}
	if depth > formatMaxDepth {
		if o.Kind == KindArray {
			b.WriteString("[Array]")
		} else {
			b.WriteString("[Object]")
		}
		return
	}
	seen[id] = true
	defer delete(seen, id)
	if o.Kind == KindArray {
		vm.formatList(b, "[", "]", len(o.Elems), func(i int) {
			vm.formatValue(b, o.Elems[i], depth+1, false, seen)
		})
		return
	}

	// Only enumerable string-keyed data properties are shown.
	var shown []PropEntry
	for _, p := range o.Props {
		if p.Flags&PropEnumerable != 0 && p.Key > SymLast {
			shown = append(shown, p)
		}
	}
	vm.formatList(b, "{", "}", len(shown), func(i int) {
		b.WriteString(vm.Atoms.AtomStr(shown[i].Key) + ": ")
		if shown[i].Flags&PropAccessor != 0 {
			b.WriteString("[Getter/Setter]")
			return
		}
		vm.formatValue(b, shown[i].Value, depth+1, false, seen)
	})
}

// formatList writes n items between open and close, eliding past formatMaxItems.
func (vm *VM) formatList(b *strings.Builder, open, close string, n int, item func(int)) {
	// Format an empty list as the bare delimiters.
	if n == 0 {
		b.WriteString(open + close)
		return
	}
	b.WriteString(open + " ")
	for i := 0; i < n && i < formatMaxItems; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		item(i)
	}
	if n > formatMaxItems {
		fmt.Fprintf(b, ", ... %d more items", n-formatMaxItems)
	}
	b.WriteString(" " + close)
}
