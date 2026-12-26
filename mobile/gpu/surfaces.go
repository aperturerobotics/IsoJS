package gpu

import (
	"sync"
	"sync/atomic"
)

// Surfaces coordinates per-canvas attached surfaces and presents published
// frames on a dedicated background goroutine.
type Surfaces struct {
	mu        sync.Mutex
	cond      sync.Cond
	slots     map[string]*surfaceSlot
	latest    map[string]Frame
	dirty     map[string]struct{}
	attaching map[string]pendingAttach
	started   bool
	stopped   bool
	done      chan struct{}

	hasFailures atomic.Bool
	failMu      sync.Mutex
	failed      []PresentFailure
}

// NewSurfaces creates a Surfaces coordinator.
func NewSurfaces() *Surfaces {
	s := &Surfaces{}
	s.cond.L = &s.mu
	return s
}

// Attach binds or resizes a native surface for canvas key without blocking on
// an in-progress presentation.
func (s *Surfaces) Attach(key string, surface *GpuSurface, width, height uint32) {
	// Register or defer attachment and start the presenter goroutine lazily.
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if s.slots == nil {
		s.slots = make(map[string]*surfaceSlot)
	}
	if _, exists := s.slots[key]; exists {
		if s.attaching == nil {
			s.attaching = make(map[string]pendingAttach)
		}
		s.attaching[key] = pendingAttach{surface: surface, width: width, height: height}
	} else {
		s.slots[key] = &surfaceSlot{attached: NewAttached(surface, width, height)}
	}
	if s.dirty == nil {
		s.dirty = make(map[string]struct{})
	}
	s.dirty[key] = struct{}{}
	if !s.started {
		s.started = true
		s.done = make(chan struct{})
		go s.presentLoop()
	}
	s.mu.Unlock()
	s.cond.Signal()
}

// Publish records the newest rendered Frame for canvas key and wakes the presenter.
func (s *Surfaces) Publish(key string, frame Frame) {
	// Keep the frame as the newest for key, and mark it for presenting if a
	// surface is attached.
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if s.latest == nil {
		s.latest = make(map[string]Frame)
	}
	s.latest[key] = frame
	_, hasSlot := s.slots[key]
	if hasSlot {
		if s.dirty == nil {
			s.dirty = make(map[string]struct{})
		}
		s.dirty[key] = struct{}{}
	}
	s.mu.Unlock()
	if hasSlot {
		s.cond.Signal()
	}
}

// Detach removes key's attached surface, waiting only for any active present on key.
func (s *Surfaces) Detach(key string) {
	// Forget the key's slot and pending present, then wait for any active present
	// on the slot before clearing its surface.
	s.mu.Lock()
	slot := s.slots[key]
	delete(s.slots, key)
	delete(s.attaching, key)
	delete(s.dirty, key)
	s.mu.Unlock()
	if slot != nil {
		slot.mu.Lock()
		slot.attached = nil
		slot.mu.Unlock()
	}
}

// Remove forgets canvas key's latest frame and pending present after the program drops the
// canvas; an attached surface stays until Detach.
func (s *Surfaces) Remove(key string) {
	s.mu.Lock()
	delete(s.latest, key)
	delete(s.dirty, key)
	s.mu.Unlock()
}

// Failures returns and clears all accumulated background presentation errors.
func (s *Surfaces) Failures() []PresentFailure {
	if !s.hasFailures.Load() {
		return nil
	}
	// Take the failures and leave none behind.
	s.failMu.Lock()
	out := s.failed
	s.failed = nil
	s.hasFailures.Store(false)
	s.failMu.Unlock()
	return out
}

// Stop halts the background presenter goroutine and releases all attached surfaces.
func (s *Surfaces) Stop() {
	// Return early if the presenter is already stopped.
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}

	// Mark the presenter stopped and collect the attached slots.
	s.stopped = true
	started := s.started
	var slots []*surfaceSlot
	if len(s.slots) > 0 {
		slots = make([]*surfaceSlot, 0, len(s.slots))
		for _, sl := range s.slots {
			slots = append(slots, sl)
		}
	}

	// Drop every pending frame and surface.
	clear(s.slots)
	clear(s.latest)
	clear(s.attaching)
	clear(s.dirty)
	s.mu.Unlock()

	// Wake the presenter and wait for it to exit if it started, then release each
	// slot's surface.
	s.cond.Broadcast()
	if started {
		<-s.done
	}
	for _, sl := range slots {
		sl.mu.Lock()
		sl.attached = nil
		sl.mu.Unlock()
	}
}

func (s *Surfaces) nextWork(work []workItem) ([]workItem, bool) {
	clear(work)
	work = work[:0]
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		if s.stopped {
			return nil, false
		}
		for key := range s.dirty {
			slot, hasSlot := s.slots[key]
			frame, hasFrame := s.latest[key]
			if !hasSlot || !hasFrame {
				continue
			}
			delete(s.dirty, key)
			var att *pendingAttach
			if pending, ok := s.attaching[key]; ok {
				cp := pending
				att = &cp
				delete(s.attaching, key)
			}
			work = append(work, workItem{key: key, slot: slot, frame: frame, attaching: att})
		}
		if len(work) > 0 {
			return work, true
		}
		s.cond.Wait()
	}
}

func (s *Surfaces) presentLoop() {
	// Continuously present ready dirty canvases until Stop is called.
	defer close(s.done)
	var blit Blit
	var work []workItem
	for {
		var ok bool
		work, ok = s.nextWork(work)
		if !ok {
			return
		}
		for _, item := range work {
			s.presentOne(item, &blit)
		}
	}
}

func (s *Surfaces) presentOne(item workItem, blit *Blit) {
	// Apply deferred attach/resize, present the frame, and record timeout or error.
	item.slot.mu.Lock()
	if item.attaching != nil {
		if item.slot.attached != nil && item.slot.attached.native == item.attaching.surface {
			item.slot.attached.Resize(item.attaching.width, item.attaching.height)
		} else {
			item.slot.attached = NewAttached(item.attaching.surface, item.attaching.width, item.attaching.height)
		}
	}
	if item.slot.attached == nil {
		item.slot.mu.Unlock()
		return
	}
	shown, err := item.slot.attached.Present(&item.frame, blit)
	if err != nil {
		item.slot.attached = nil
		item.slot.mu.Unlock()
		s.failMu.Lock()
		s.failed = append(s.failed, PresentFailure{Key: item.key, Reason: err.Error()})
		s.hasFailures.Store(true)
		s.failMu.Unlock()
		return
	}
	item.slot.mu.Unlock()
	if shown == ShownTimeout {
		// A timed-out present tries again unless the canvas was removed meanwhile.
		s.mu.Lock()
		if _, live := s.latest[item.key]; live && !s.stopped {
			s.dirty[item.key] = struct{}{}
		}
		s.mu.Unlock()
		s.cond.Signal()
	}
}
