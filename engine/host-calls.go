package engine

import (
	"context"
	"sync"

	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/vm"
)

// HostBoundary is one VM's side of the host boundary: it crosses host values
// into the program and owns the asynchronous host calls the program starts.
//
// An asynchronous call is queued when the program makes it and launched at
// the VM's next handover. What its work produces waits in a ready list until
// the VM thread settles it: Settle converts each result, locates a rejected
// error at the call, and puts the settlement in the VM's inbox, which the
// driver delivers one entry at a time between job drains. Everything but the
// ready list belongs to the VM thread.
type HostBoundary struct {
	v      *vm.Vm
	launch Launcher
	ctx    context.Context
	// queued is the calls waiting for launch, by their promise.
	queued map[vm.Id]*hostCall

	mu sync.Mutex
	// ready is the launched calls whose work finished, in finishing order.
	ready []*hostCall
	// signal has a value while ready is not empty.
	signal chan struct{}
}

// Launcher starts the work of a launched host call; done must be called once
// with its result, from any goroutine.
type Launcher func(ctx context.Context, work func(context.Context) hostfunc.HostResult, done func(hostfunc.HostResult))

// LaunchGo runs each call's work on its own goroutine.
func LaunchGo(ctx context.Context, work func(context.Context) hostfunc.HostResult, done func(hostfunc.HostResult)) {
	go func() { done(work(ctx)) }()
}

// LaunchInline runs each call's work at launch, on the VM thread. A call
// whose work finishes at once settles in launch order, as psychoscript's
// driver settles a future that is ready the first time it polls it.
func LaunchInline(ctx context.Context, work func(context.Context) hostfunc.HostResult, done func(hostfunc.HostResult)) {
	done(work(ctx))
}

// hostCall is one asynchronous host call: the promise it returned, where
// the program made it, and its work and result.
type hostCall struct {
	promise vm.Id
	label   string
	site    vm.CallSite
	work    func(context.Context) hostfunc.HostResult
	result  hostfunc.HostResult
}

// NewHostBoundary makes v's host boundary, launching calls with launch under
// ctx, and takes over v's launch hook.
func NewHostBoundary(ctx context.Context, v *vm.Vm, launch Launcher) *HostBoundary {
	b := &HostBoundary{
		v:      v,
		launch: launch,
		ctx:    ctx,
		queued: map[vm.Id]*hostCall{},
		signal: make(chan struct{}, 1),
	}
	v.Host.OnLaunch = func(*vm.Vm) { b.launchQueued() }
	return b
}

// Install defines the global name as the host value hv crossed into the
// program, its functions labeled by their path from name.
func (b *HostBoundary) Install(name string, hv hostfunc.HostValue) error {
	val, err := fromHost(b, &hv, name, 0, nil)
	if err != nil {
		return b.v.Throw(err.val)
	}
	b.v.Global(name, val)
	return nil
}

// queue records a call whose work runs later and returns its promise.
func (b *HostBoundary) queue(label string, site vm.CallSite, work func(context.Context) hostfunc.HostResult) vm.Value {
	p := b.v.NewPromise()
	b.queued[p] = &hostCall{promise: p, label: label, site: site, work: work}
	b.v.Host.Queued = append(b.v.Host.Queued, p)
	return vm.ObjValue(p)
}

// launchQueued starts the queued calls in the order the program made them,
// then settles what finished.
func (b *HostBoundary) launchQueued() {
	// Take the queue, then launch each call, counting it as in flight.
	v := b.v
	ids := v.Host.Queued
	v.Host.Queued = nil
	for _, p := range ids {
		c := b.queued[p]
		if c == nil {
			continue
		}
		delete(b.queued, p)
		v.Host.WaitingCnt++
		b.launch(b.ctx, c.work, func(r hostfunc.HostResult) {
			// Hand the result to the VM thread and wake a waiter.
			c.result = r
			b.mu.Lock()
			b.ready = append(b.ready, c)
			b.mu.Unlock()
			select {
			case b.signal <- struct{}{}:
			default:
			}
		})
	}
	b.Settle()
}

// Wait blocks until a launched call finishes or ctx ends, then settles what
// finished.
func (b *HostBoundary) Wait(ctx context.Context) error {
	select {
	case <-b.signal:
	case <-ctx.Done():
		return ctx.Err()
	}
	b.Settle()
	return nil
}

// Settle moves the finished calls' results into the VM's inbox, in the
// order they finished. It runs on the VM thread.
func (b *HostBoundary) Settle() {
	// Take the finished calls, then settle each through the inbox.
	b.mu.Lock()
	done := b.ready
	b.ready = nil
	b.mu.Unlock()
	v := b.v
	for _, c := range done {
		v.EnqueueInbox(c.promise, b.settlement(c))
		v.Host.WaitingCnt--
	}
}

// settlement converts call c's result: a value the program cannot take, or
// what the host threw, rejects its promise, located at the call.
func (b *HostBoundary) settlement(c *hostCall) vm.Settlement {
	// Cross the value or the thrown value, then locate a rejection.
	v := b.v
	var e vm.Value
	if c.result.Thrown != nil {
		e = thrownValue(b, c.result.Thrown, c.label)
	} else {
		out, terr := fromHost(b, &c.result.Value, c.label, 0, &lends{})
		if terr == nil {
			return vm.Settlement{Value: out}
		}
		e = terr.val
	}
	v.LocateSettled(e, c.site, c.promise)
	return vm.Settlement{Err: e, IsErr: true}
}
