package sessions

import (
	"sync"
)

// Worker owns a background goroutine that executes stretches of VM compute off the
// driving goroutine while routing host work back through Home.
type Worker struct {
	toWorker   chan *Running
	fromWorker *homeQueue
	pending    Future
	wg         sync.WaitGroup
	closeOnce  sync.Once
}

// Compute hands r to the worker goroutine for its next stretch of compute.
func (w *Worker) Compute(r *Running) {
	if w.toWorker != nil {
		w.toWorker <- r
	}
}

// Poll drives any pending awaited future and executes host jobs handed back by the worker
// until the run returns (r, true) or blocks waiting for the worker (nil, false).
func (w *Worker) Poll(wake func()) (*Running, bool) {
	// Cooperatively drain pending futures and worker messages, re-checking once after registering wake.
	registered := false
	for {
		if w.pending != nil {
			_, ready := w.pending.Poll(wake)
			if !ready {
				return nil, false
			}
			w.pending = nil
			registered = false
		}
		msg, ok, closed := w.fromWorker.tryRecv()
		if ok {
			switch msg.kind {
			case toHomeJob:
				msg.job()
			case toHomeAwait:
				w.pending = msg.future
			case toHomeBack:
				return msg.run, true
			case toHomePanicked:
				panic(msg.panicV)
			}
			continue
		}
		if closed {
			return nil, false
		}
		if registered {
			return nil, false
		}
		w.fromWorker.setWaker(wake)
		registered = true
	}
}

// Reclaim waits for the run to come back from the worker without executing any host jobs
// or futures, canceling any pending awaited future so the worker unblocks cleanly.
func (w *Worker) Reclaim() *Running {
	// Cancel any pending future first so the worker unblocks from BlockOn.
	if w.pending != nil {
		w.pending.Cancel()
		w.pending = nil
	}
	for {
		msg, ok := w.fromWorker.recv()
		if !ok {
			return nil
		}
		switch msg.kind {
		case toHomeJob:
			// Discard job without running host code and unblock the waiting worker.
			if msg.cancel != nil {
				msg.cancel()
			}
		case toHomeAwait:
			msg.future.Cancel()
		case toHomeBack:
			return msg.run
		case toHomePanicked:
			return nil
		}
	}
}

// Close stops the worker goroutine and waits for it to exit.
func (w *Worker) Close() {
	w.closeOnce.Do(func() {
		// Cancel pending future, close channels, and wait for the worker goroutine to exit.
		if w.pending != nil {
			w.pending.Cancel()
			w.pending = nil
		}
		close(w.toWorker)
		w.fromWorker.close()
		w.wg.Wait()
	})
}
