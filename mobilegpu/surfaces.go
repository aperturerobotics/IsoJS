package mobilegpu

import (
	"sync"
	"sync/atomic"
	"time"
)

// Surfaces coordinates asynchronous presentation of a run's canvases into
// attached native surfaces on a dedicated background goroutine.
type Surfaces struct {
	provider DeviceProvider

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
	failedMu    sync.Mutex
	failed      []PresentFailure

	statsMu sync.Mutex
	stats   GpuStats
}

// NewSurfaces creates a Surfaces coordinator using provider to check active device generations.
func NewSurfaces(provider DeviceProvider) *Surfaces {
	s := &Surfaces{provider: provider}
	s.cond.L = &s.mu
	return s
}

// Attach binds or resizes a native surface for canvas key and ensures the presenter loop is running.
func (s *Surfaces) Attach(key string, surface *GpuSurface, width, height uint32) {
	// Record the attachment as new or as a pending resize, mark the canvas dirty
	// and start the presenter.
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
		att := NewAttached(surface, width, height)
		att.provider = s.provider
		s.slots[key] = &surfaceSlot{attached: att}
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

// Detach unbinds key, waiting only for any in-progress present on key to finish.
func (s *Surfaces) Detach(key string) {
	// Forget the pending attachment and the slot under the lock.
	s.mu.Lock()
	delete(s.attaching, key)
	slot := s.slots[key]
	delete(s.slots, key)
	s.mu.Unlock()
	if slot != nil {
		slot.mu.Lock()
		att := slot.attached
		slot.attached = nil
		slot.mu.Unlock()
		if att != nil {
			att.Close()
		}
	}
}

// Frame records the newest rendered Frame for canvas key and wakes the presenter if attached.
func (s *Surfaces) Frame(key string, frame Frame) {
	// Store the frame, mark it dirty and note whether a slot is waiting for it.
	s.mu.Lock()
	if s.latest == nil {
		s.latest = make(map[string]Frame)
	}
	if s.dirty == nil {
		s.dirty = make(map[string]struct{})
	}
	s.latest[key] = frame
	s.dirty[key] = struct{}{}
	_, wake := s.slots[key]
	s.mu.Unlock()
	if wake {
		s.cond.Signal()
	}
}

// Clear forgets cached frames (for example after a device loss).
func (s *Surfaces) Clear() {
	s.mu.Lock()
	clear(s.latest)
	clear(s.dirty)
	s.mu.Unlock()
}

// Failures drains and returns accumulated presentation failures.
func (s *Surfaces) Failures() []PresentFailure {
	if !s.hasFailures.Load() {
		return nil
	}
	// Take the accumulated failures.
	s.failedMu.Lock()
	out := s.failed
	s.failed = nil
	s.hasFailures.Store(false)
	s.failedMu.Unlock()
	return out
}

// Stats returns a snapshot of presentation statistics.
func (s *Surfaces) Stats() GpuStats {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	return s.stats
}

// Stop terminates the presenter goroutine and releases all attached surfaces.
func (s *Surfaces) Stop() {
	// Stop accepting work and drop the queued frames and attachments.
	s.mu.Lock()
	s.stopped = true
	clear(s.latest)
	clear(s.attaching)

	// Take the slots and the presenter's done channel.
	var slots []*surfaceSlot
	if len(s.slots) > 0 {
		slots = make([]*surfaceSlot, 0, len(s.slots))
		for _, sl := range s.slots {
			slots = append(slots, sl)
		}
		clear(s.slots)
	}
	done := s.done
	s.mu.Unlock()

	// Wake the presenter, wait for it to exit, then close each slot's surface.
	s.cond.Broadcast()
	if done != nil {
		<-done
	}
	for _, sl := range slots {
		sl.mu.Lock()
		att := sl.attached
		sl.attached = nil
		sl.mu.Unlock()
		if att != nil {
			att.Close()
		}
	}
}

func (s *Surfaces) presentLoop() {
	defer close(s.done)
	var blit Blit
	var work []presentWork
	for {
		clear(work)
		work = work[:0]
		s.mu.Lock()
		for {
			if s.stopped {
				s.mu.Unlock()
				return
			}
			for key := range s.dirty {
				slot, hasSlot := s.slots[key]
				frame, hasFrame := s.latest[key]
				if !hasSlot || !hasFrame {
					continue
				}
				delete(s.dirty, key)
				var pending *pendingAttach
				if pa, ok := s.attaching[key]; ok {
					delete(s.attaching, key)
					cp := pa
					pending = &cp
				}
				work = append(work, presentWork{key: key, slot: slot, frame: frame, attaching: pending})
			}
			if len(work) > 0 {
				break
			}
			s.cond.Wait()
		}
		s.mu.Unlock()

		for _, item := range work {
			item.slot.mu.Lock()
			if item.attaching != nil {
				if item.slot.attached != nil && item.slot.attached.native == item.attaching.surface {
					item.slot.attached.Resize(item.attaching.width, item.attaching.height)
				} else {
					if item.slot.attached != nil {
						item.slot.attached.Close()
					}
					att := NewAttached(item.attaching.surface, item.attaching.width, item.attaching.height)
					att.provider = s.provider
					item.slot.attached = att
				}
			}
			if s.provider != nil {
				cur := s.provider.Current()
				if cur == nil || cur.Generation != item.frame.Dev.Generation {
					item.slot.mu.Unlock()
					continue
				}
			}
			if item.slot.attached == nil {
				item.slot.mu.Unlock()
				continue
			}

			started := time.Now()
			shown, err := item.slot.attached.Present(&item.frame, &blit)
			if err == nil && shown == ShownYes {
				elapsedUS := float64(time.Since(started).Nanoseconds()) / 1e3
				s.statsMu.Lock()
				s.stats.PresentedCount++
				s.stats.TotalMicros += elapsedUS
				s.statsMu.Unlock()
			}
			switch {
			case err != nil:
				item.slot.attached.Close()
				item.slot.attached = nil
				item.slot.mu.Unlock()
				s.failedMu.Lock()
				s.failed = append(s.failed, PresentFailure{Key: item.key, Reason: err.Error()})
				s.hasFailures.Store(true)
				s.failedMu.Unlock()
			case shown == ShownTimeout:
				item.slot.mu.Unlock()
				s.mu.Lock()
				s.dirty[item.key] = struct{}{}
				s.mu.Unlock()
			default:
				item.slot.mu.Unlock()
			}
		}
	}
}
