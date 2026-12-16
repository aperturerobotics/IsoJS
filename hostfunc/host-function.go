package hostfunc

import (
	"context"
	"fmt"
)

// HostFunction defines a callable function exposed to programs by the host.
type HostFunction struct {
	name           string
	length         uint8
	bodyKind       hostBodyKind
	syncFn         SyncHostFunc
	asyncFn        AsyncHostFunc
	taskFn         TaskHostFunc
	directFn       DirectHostFunc
	lostMessage    string
	thenable       bool
	idempotent     bool
	constructible  bool
	takesFunctions bool
	snapshot       *SnapshotHooks
	ownName        bool
	properties     []HostProperty
	suspendGuard   *SuspendGuard
}

// NewHostFunction creates a synchronous HostFunction.
func NewHostFunction(fn SyncHostFunc) *HostFunction {
	return &HostFunction{
		bodyKind: bodySync,
		syncFn:   fn,
	}
}

func (f *HostFunction) clone() *HostFunction {
	cp := *f
	return &cp
}

// Named returns a copy of f with its own Function.prototype.name set.
func (f *HostFunction) Named(name string) *HostFunction {
	// Copy the function descriptor and mark its name as explicit.
	cp := f.clone()
	cp.name = name
	cp.ownName = true
	return cp
}

// Length returns a copy of f with its Function.prototype.length set.
func (f *HostFunction) Length(length uint8) *HostFunction {
	cp := f.clone()
	cp.length = length
	return cp
}

// Thenable marks a synchronous function as sync-thenable. It panics on async functions.
func (f *HostFunction) Thenable() *HostFunction {
	// Reject async functions because sync-thenable only applies to synchronous calls.
	if f.IsAsync() {
		panic("A sync-thenable function is synchronous.")
	}
	cp := f.clone()
	cp.thenable = true
	return cp
}

// Idempotent marks an async function as safe to re-run after resume. It panics on sync functions.
func (f *HostFunction) Idempotent() *HostFunction {
	// Reject non-async functions because idempotent only applies to async calls.
	if !f.IsAsync() {
		panic("idempotent applies only to async functions.")
	}
	cp := f.clone()
	cp.idempotent = true
	return cp
}

// Constructible allows the function to be called with new.
func (f *HostFunction) Constructible() *HostFunction {
	cp := f.clone()
	cp.constructible = true
	return cp
}

// TakesFunctions allows host functions inside arguments to be passed back intact.
func (f *HostFunction) TakesFunctions() *HostFunction {
	cp := f.clone()
	cp.takesFunctions = true
	return cp
}

// Properties attaches own properties to the function object.
func (f *HostFunction) Properties(props ...HostProperty) *HostFunction {
	// Copy the properties slice so later caller mutations do not affect f.
	cp := f.clone()
	cp.properties = make([]HostProperty, len(props))
	copy(cp.properties, props)
	return cp
}

// Snapshot attaches encode/decode hooks for saving and restoring returned functions.
func (f *HostFunction) Snapshot(encode SnapshotEncode, decode SnapshotDecode) *HostFunction {
	cp := f.clone()
	cp.snapshot = &SnapshotHooks{Encode: encode, Decode: decode}
	return cp
}

// BlocksSuspend attaches a SuspendGuard to the function.
func (f *HostFunction) BlocksSuspend(guard *SuspendGuard) *HostFunction {
	cp := f.clone()
	cp.suspendGuard = guard
	return cp
}

// Name returns the function name.
func (f *HostFunction) Name() string { return f.name }

// CallType returns how calls to this function reach the program.
func (f *HostFunction) CallType() CallType {
	if f.IsAsync() {
		return CallTypeAsync
	}
	if f.thenable {
		return CallTypeSyncThenable
	}
	return CallTypeSync
}

// Arity returns the length the program sees on the function, as Length set it.
func (f *HostFunction) Arity() uint8 { return f.length }

// IsAsync reports whether the function is asynchronous.
func (f *HostFunction) IsAsync() bool { return f.bodyKind == bodyAsync || f.bodyKind == bodyTask }

// IsIdempotent reports whether the function is marked idempotent.
func (f *HostFunction) IsIdempotent() bool { return f.idempotent }

// IsConstructible reports whether the function may be invoked with new.
func (f *HostFunction) IsConstructible() bool { return f.constructible }

// AcceptsFunctions reports whether the function accepts host functions in arguments.
func (f *HostFunction) AcceptsFunctions() bool { return f.takesFunctions }

// GetProperties returns a copy of the function own properties.
func (f *HostFunction) GetProperties() []HostProperty {
	out := make([]HostProperty, len(f.properties))
	copy(out, f.properties)
	return out
}

// SuspendGuard returns the attached SuspendGuard, if any.
func (f *HostFunction) SuspendGuard() *SuspendGuard { return f.suspendGuard }

// SnapshotHooks returns the attached SnapshotHooks, if any.
func (f *HostFunction) SnapshotHooks() *SnapshotHooks { return f.snapshot }

// CallSync invokes a synchronous or direct host function.
func (f *HostFunction) CallSync(args []HostValue, call *Call) Returned {
	switch f.bodyKind {
	case bodySync:
		return f.syncFn(args, call)
	case bodyDirect:
		return ReturnNow(f.directFn(args, call))
	case bodyLost:
		return ReturnNow(ErrResult(ErrorValue(NewHostError(f.lostMessage))))
	case bodyTask:
		t := f.taskFn(args)
		return ReturnPending(func(ctx context.Context) HostResult { return awaitTask(ctx, t) })
	default:
		return ReturnPending(func(ctx context.Context) HostResult {
			return f.asyncFn(ctx, args, call)
		})
	}
}

// CallAsync invokes an asynchronous host function.
func (f *HostFunction) CallAsync(ctx context.Context, args []HostValue, call *Call) HostResult {
	// Run async bodies directly; adapt sync bodies by awaiting any pending future.
	switch f.bodyKind {
	case bodyAsync:
		return f.asyncFn(ctx, args, call)
	case bodyTask:
		return awaitTask(ctx, f.taskFn(args))
	}
	ret := f.CallSync(args, call)
	if ret.Kind == ReturnedNow {
		return ret.Now
	}
	return ret.Future(ctx)
}

// String implements fmt.Stringer.
func (f *HostFunction) String() string {
	return fmt.Sprintf("[Function %s]", f.name)
}
