package mobile

import (
	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/mobile/gpu"
)

// LiveContext is what an encoder's posts may do with their live run.
type LiveContext struct {
	run *LiveRun
}

// Deliver hands message to the run as if the app delivered it, and reports whether it was
// taken (false once the run has ended or its inbox is full).
func (c LiveContext) Deliver(message core.HostValue) bool {
	if c.run == nil {
		return false
	}
	return c.run.DeliverValue(message) == nil
}

// Interrupted reports whether the app paused or stopped the run: a wait on the run's
// goroutine should end then. The zero context has no run and reports false.
func (c LiveContext) Interrupted() bool {
	if c.run == nil {
		return false
	}
	return c.run.Interrupted() || c.run.isPaused()
}

// Wake wakes the run: its encoder's Due is called soon, on the run's goroutine.
func (c LiveContext) Wake() {
	if c.run == nil {
		return
	}
	c.run.woken.Store(true)
	c.run.wakeAll()
}

// PostLocation returns the line and column of the __host.post the run is handling, when the
// engine knows it.
func (c LiveContext) PostLocation() *core.Location {
	// Copy the location of the post under the run's lock.
	if c.run == nil {
		return nil
	}
	c.run.mu.Lock()
	defer c.run.mu.Unlock()
	if c.run.postAt == nil {
		return nil
	}
	at := *c.run.postAt
	return &at
}

// Handler returns the run's handler (call it on the run's goroutine), or nil without a run.
func (c LiveContext) Handler() LiveHandler {
	if c.run == nil {
		return nil
	}
	return c.run.handler
}

// OnGpuCanvas tells the run's handler of a GPU canvas's state, when it is a
// LiveGpuCanvasHandler.
func (c LiveContext) OnGpuCanvas(key *string, state gpu.GpuCanvasState) {
	if c.run == nil {
		return
	}
	if h, ok := c.run.handler.(LiveGpuCanvasHandler); ok {
		h.OnGpuCanvas(key, state)
	}
}

// Gpu adapts the context to gpu.LiveContext, for a gpu.LiveGpu an encoder's posts keep.
func (c LiveContext) Gpu() gpu.LiveContext {
	return gpuContext{c}
}
