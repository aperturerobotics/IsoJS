package program

// offloadWorker runs compute stretches of a Running program on a dedicated
// background goroutine so the caller's async driver stays responsive.
type offloadWorker struct {
	jobs   chan *Running
	done   chan *Running
	closed bool
}

func spawnOffloadWorker() *offloadWorker {
	// Start a single background goroutine that processes one compute stretch at a time.
	w := &offloadWorker{
		jobs: make(chan *Running, 1),
		done: make(chan *Running, 1),
	}
	go func() {
		for r := range w.jobs {
			runComputeStretch(r)
			w.done <- r
		}
	}()
	return w
}

func runComputeStretch(r *Running) {
	// Advance frames and drive microtasks until the VM yields, finishes, or blocks.
	if r.VM.CPU != nil {
		r.VM.CPU.Enter()
		defer r.VM.CPU.Leave(false)
	}
	r.VM.CooperativeBlock = true
	r.VM.ContinueFrames()
	if !r.VM.Suspended && r.VM.PendingBlock == nil {
		r.VM.Drive()
	}
	r.VM.CooperativeBlock = false
}

func (w *offloadWorker) compute(r *Running) {
	w.jobs <- r
}

func (w *offloadWorker) doneChan() <-chan *Running {
	return w.done
}

func (w *offloadWorker) reclaim() *Running {
	// Wait for the in-flight compute stretch to return and shut down the worker.
	r := <-w.done
	w.close()
	return r
}

func (w *offloadWorker) close() {
	// Close the job channel once so the background goroutine exits cleanly.
	if !w.closed {
		w.closed = true
		close(w.jobs)
	}
}
