package mobile

import (
	"strconv"
	"sync"
	"time"
)

var (
	maxInFlightMsg  = "at most " + strconv.Itoa(MaxInFlight) + " requests in flight"
	maxPerSecondMsg = "at most " + strconv.Itoa(MaxPerSecond) + " requests a second"
)

// FetchBudget enforces per-run concurrency and per-second rate limits for fetch requests.
type FetchBudget struct {
	mu       sync.Mutex
	inFlight int
	recent   []time.Time
	now      func() time.Time
}

// NewFetchBudget creates a FetchBudget using time.Now.
func NewFetchBudget() *FetchBudget {
	return &FetchBudget{now: time.Now}
}

// Admit checks concurrency and rate limits and reserves a fetch slot if permitted.
func (b *FetchBudget) Admit() *FetchRejection {
	// Hold the lock until the call returns.
	b.mu.Lock()
	defer b.mu.Unlock()

	// Evict timestamps older than one second from the sliding window.
	var now time.Time
	if b.now != nil {
		now = b.now()
	} else {
		now = time.Now()
	}
	cutoff := now.Add(-time.Second)
	drop := 0
	for drop < len(b.recent) && !b.recent[drop].After(cutoff) {
		drop++
	}
	if drop > 0 {
		b.recent = append(b.recent[:0], b.recent[drop:]...)
	}

	// Enforce in-flight and per-second caps.
	if b.inFlight >= MaxInFlight {
		return RateLimitedRejection(maxInFlightMsg)
	}
	if len(b.recent) >= MaxPerSecond {
		return RateLimitedRejection(maxPerSecondMsg)
	}
	b.inFlight++
	b.recent = append(b.recent, now)
	return nil
}

// Release decrements the in-flight counter when a fetch finishes.
func (b *FetchBudget) Release() {
	b.mu.Lock()
	if b.inFlight > 0 {
		b.inFlight--
	}
	b.mu.Unlock()
}
