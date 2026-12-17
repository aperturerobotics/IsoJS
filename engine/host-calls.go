package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/vm"
)

// HostBoundary is one VM's side of the host boundary: it crosses host values
// into the program and owns the asynchronous host calls the program starts.
//
// An asynchronous call is a hostfunc.Task, as psychoscript's driver holds a
// future. It is queued when the program makes it and polled once at the
// VM's next handover; what is done then goes straight to the VM's inbox.
// One that is not done is polled again each time it wakes: the driver polls
// the woken calls at the top of each step, in the order they woke, and puts
// each that finished in the inbox, which it delivers one entry at a time
// between job drains. Everything but the woken list belongs to the VM
// thread.
type HostBoundary struct {
	v      *vm.Vm
	launch Launcher
	ctx    context.Context
	// calls is each call that has not settled, queued or launched, by its
	// promise; it keeps each promise a root until the call settles.
	calls map[vm.Id]*hostCall
	// hosted is each host function that crossed in a result, by the program
	// function wrapping it, which a function that takes functions gets back
	// as itself. Each key is a root, so its id is never reused while the
	// entry stands.
	hosted map[vm.Id]*hostfunc.HostFunction
	// installing is set while Install crosses a global, whose functions do
	// not pass back.
	installing bool
	// promiseLike is the prototype of sync-thenable results, or NoID.
	promiseLike vm.Id
	// namespaces is each installed namespace, by its root reference's name.
	namespaces map[vm.Atom]*hostfunc.Namespace

	mu sync.Mutex
	// woken is the launched calls that woke, in waking order; a call may be
	// in it more than once.
	woken []*hostCall
	// anyWoken is set while woken is not empty, read without mu each step.
	anyWoken atomic.Bool
	// signal has a value once a call wakes.
	signal chan struct{}
}

// Launcher makes the task that runs the work of an asynchronous host call
// whose body is not a task of its own. The task's first poll is the call's
// launch.
type Launcher func(ctx context.Context, work func(context.Context) hostfunc.HostResult) hostfunc.Task

// LaunchGo runs each call's work on its own goroutine, started at launch.
func LaunchGo(ctx context.Context, work func(context.Context) hostfunc.HostResult) hostfunc.Task {
	return &goTask{ctx: ctx, work: work}
}

// LaunchInline runs each call's work at launch, on the VM thread. A call
// whose work finishes at once settles in launch order, as psychoscript's
// driver settles a future that is ready the first time it polls it.
func LaunchInline(ctx context.Context, work func(context.Context) hostfunc.HostResult) hostfunc.Task {
	return inlineTask(func() hostfunc.HostResult { return work(ctx) })
}

// inlineTask runs its work when first polled.
type inlineTask func() hostfunc.HostResult

// Poll runs the work.
func (t inlineTask) Poll(func()) (hostfunc.HostResult, bool) { return t(), true }

// goTask runs its work on a goroutine its first poll starts, waking the
// poller when it is done.
type goTask struct {
	ctx  context.Context
	work func(context.Context) hostfunc.HostResult

	mu      sync.Mutex
	started bool
	done    bool
	result  hostfunc.HostResult
	wake    func()
}

// Poll starts the work, or returns its result once it is done.
func (t *goTask) Poll(wake func()) (hostfunc.HostResult, bool) {
	// Answer the result, or keep wake and start the work once.
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return t.result, true
	}
	t.wake = wake
	if !t.started {
		t.started = true
		go t.run()
	}
	return hostfunc.HostResult{}, false
}

// run does the work and wakes the poller.
func (t *goTask) run() {
	// Do the work, store its result, then wake the poller.
	r := t.work(t.ctx)
	t.mu.Lock()
	t.done, t.result = true, r
	wake := t.wake
	t.mu.Unlock()
	wake()
}

// hostCall is one asynchronous host call: the promise it returned, where
// the program made it, and its task.
type hostCall struct {
	promise vm.Id
	label   string
	site    vm.CallSite
	task    hostfunc.Task
	// wake puts the call on the woken list.
	wake func()
	// launched is set once launchQueued polled the call the first time.
	launched bool
	// done is set once the call settled; a stale wake of it is ignored.
	done bool
}

// roots passes the collector each unsettled call's promise, each program
// function wrapping a host function, and the promise-like prototype.
func (b *HostBoundary) roots(visit func(vm.Value)) {
	for p := range b.calls {
		visit(vm.ObjValue(p))
	}
	for id := range b.hosted {
		visit(vm.ObjValue(id))
	}
	visit(vm.ObjValue(b.promiseLike))
}

// NewHostBoundary makes v's host boundary, launching calls with launch under
// ctx, and takes over v's launch hook and host tasks.
func NewHostBoundary(ctx context.Context, v *vm.Vm, launch Launcher) *HostBoundary {
	// Make the boundary, then hook the VM's launches, tasks and namespaces.
	b := &HostBoundary{
		v:           v,
		launch:      launch,
		ctx:         ctx,
		calls:       map[vm.Id]*hostCall{},
		hosted:      map[vm.Id]*hostfunc.HostFunction{},
		promiseLike: vm.NoID,
		namespaces:  map[vm.Atom]*hostfunc.Namespace{},
		signal:      make(chan struct{}, 1),
	}
	v.Host.OnLaunch = func(*vm.Vm) { b.launchQueued() }
	v.AddRoots(b.roots)
	v.Host.Tasks = b
	v.Host.OnNamespace = func(_ *vm.Vm, id vm.Id, args []vm.Value, _ vm.Value) vm.Res {
		return callNamespace(b, id, args)
	}
	v.Host.NamespaceKeys = func(_ *vm.Vm, id vm.Id) ([]string, error) {
		return namespaceKeys(b, id)
	}
	return b
}

// Install defines the global name as the host value hv crossed into the
// program, its functions labeled by their path from name.
func (b *HostBoundary) Install(name string, hv hostfunc.HostValue) error {
	// Cross the value as a global, then define it.
	b.installing = true
	val, err := fromHost(b, &hv, name, 0, nil)
	b.installing = false
	if err != nil {
		return b.v.Throw(err.val)
	}
	b.v.Global(name, val)
	return nil
}

// queue records a call whose task is polled from launch on and returns its
// promise.
func (b *HostBoundary) queue(label string, site vm.CallSite, task hostfunc.Task) vm.Value {
	// Make the call and its wake, then queue it for launch.
	p := b.v.NewPromise()
	c := &hostCall{promise: p, label: label, site: site, task: task}
	c.wake = func() {
		// List the call as woken, then signal a waiting driver.
		b.mu.Lock()
		b.woken = append(b.woken, c)
		b.anyWoken.Store(true)
		b.mu.Unlock()
		select {
		case b.signal <- struct{}{}:
		default:
		}
	}
	b.calls[p] = c
	b.v.Host.Queued = append(b.v.Host.Queued, p)
	return vm.ObjValue(p)
}

// launchQueued polls each queued call once, in the order the program made
// them, counting it as in flight until it settles.
func (b *HostBoundary) launchQueued() {
	v := b.v
	ids := v.Host.Queued
	v.Host.Queued = nil
	for _, p := range ids {
		c := b.calls[p]
		if c == nil || c.launched {
			continue
		}
		c.launched = true
		v.Host.WaitingCnt++
		b.poll(c)
	}
}

// poll polls call c, settling it through the inbox once its task is done.
func (b *HostBoundary) poll(c *hostCall) {
	// Poll; once done, settle the call through the inbox.
	r, done := c.task.Poll(c.wake)
	if !done {
		return
	}
	c.done = true
	delete(b.calls, c.promise)
	b.v.EnqueueInbox(c.promise, b.settlement(c, r))
	b.v.Host.WaitingCnt--
}

// Woken reports whether a launched call woke since the last PollWoken.
func (b *HostBoundary) Woken() bool { return b.anyWoken.Load() }

// PollWoken polls the calls that woke, in the order they woke.
func (b *HostBoundary) PollWoken() {
	// Take the woken calls, then poll each still in flight.
	b.mu.Lock()
	woken := b.woken
	b.woken = nil
	b.anyWoken.Store(false)
	b.mu.Unlock()
	for _, c := range woken {
		if !c.done {
			b.poll(c)
		}
	}
}

// Wait blocks until a launched call wakes, the run's wait deadline passes
// (vm.WaitDeadline) or ctx ends. The driver polls what woke on its next step;
// past the deadline the run has a TimeoutExceeded fatal error, which ends its
// next drive.
func (b *HostBoundary) Wait(ctx context.Context) error {
	if b.Woken() {
		return nil
	}
	_, _, err := waitHost(ctx, b.v, b.signal)
	return err
}

// waitHost blocks until wake delivers, v's wait deadline passes or ctx ends,
// recording the wait on v's clock. It gives what wake delivered and true, or
// false past the deadline, where v has a TimeoutExceeded fatal error.
func waitHost[T any](ctx context.Context, v *vm.Vm, wake <-chan T) (got T, ok bool, err error) {
	// Arm a timer for the deadline, when the run has one.
	var expired <-chan time.Time
	if at, ok := v.WaitDeadline(); ok {
		t := time.NewTimer(time.Until(at))
		defer t.Stop()
		expired = t.C
	}

	// Wait, then charge the wait to the run.
	since := time.Now()
	select {
	case got = <-wake:
		ok = true
	case <-expired:
	case <-ctx.Done():
		return got, false, ctx.Err()
	}
	v.Waited(since)
	return got, ok, nil
}

// settlement converts call c's result r: a value the program cannot take,
// or what the host threw, rejects its promise, located at the call.
func (b *HostBoundary) settlement(c *hostCall, r hostfunc.HostResult) vm.Settlement {
	// Cross the value or the thrown value, then locate a rejection.
	v := b.v
	var e vm.Value
	if r.Thrown != nil {
		e = thrownValue(b, r.Thrown, c.label)
	} else {
		out, terr := fromHost(b, &r.Value, c.label, 0, &lends{})
		if terr == nil {
			return vm.Settlement{Value: out}
		}
		e = terr.val
	}
	v.LocateSettled(e, c.site, c.promise)
	return vm.Settlement{Err: e, IsErr: true}
}
