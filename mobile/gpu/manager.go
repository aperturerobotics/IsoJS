package gpu

import (
	"errors"
	"sync"
)

// Manager coordinates asynchronous creation, sharing, loss recovery, and submission serialization
// for the process's GPU device.
type Manager struct {
	mu             sync.Mutex
	cond           *sync.Cond
	state          devState
	dev            *Dev
	unavailable    string
	unavailableErr error
	generation     uint64
	listeners      []LossListener
	submitsMu      sync.Mutex
	factory        func(generation uint64) (*Dev, error)
}

// NewManager creates a Manager with an optional custom device factory.
func NewManager(factory func(generation uint64) (*Dev, error)) *Manager {
	m := &Manager{factory: factory}
	m.cond = sync.NewCond(&m.mu)
	return m
}

// Prepare starts making the device asynchronously if it is idle.
func (m *Manager) Prepare() {
	// Transition from Idle to Making and spawn device creation.
	m.mu.Lock()
	if m.state != stateIdle {
		m.mu.Unlock()
		return
	}
	m.state = stateMaking
	m.mu.Unlock()
	go m.makeAndPublish()
}

func (m *Manager) makeAndPublish() {
	// Allocate the next generation, invoke the factory, and broadcast readiness.
	m.mu.Lock()
	m.generation++
	gen := m.generation
	factory := m.factory
	m.mu.Unlock()

	// Make the device with the factory, and treat a failure set by GpuFailDevices
	// as the factory's failure.
	if factory == nil {
		factory = defaultFactory
	}
	dev, err := factory(gen)
	if failErr := failDevice(); failErr != nil {
		dev, err = nil, failErr
	}

	// Publish the outcome and wake every waiter and listener.
	m.mu.Lock()
	if err != nil {
		m.state = stateUnavailable
		m.dev = nil
		m.unavailable = err.Error()
		m.unavailableErr = errors.New(m.unavailable)
	} else {
		m.state = stateReady
		dev.manager = m
		m.dev = dev
		m.unavailable = ""
		m.unavailableErr = nil
	}
	listeners := append([]LossListener(nil), m.listeners...)
	m.cond.Broadcast()
	m.mu.Unlock()

	// Tell each listener a device is ready.
	for _, l := range listeners {
		l.Replaced()
	}
}

// Ready returns the device or error if finished, and ready=false if idle or still making.
func (m *Manager) Ready() (*Dev, error, bool) {
	// Inspect current state without blocking.
	m.mu.Lock()
	state := m.state
	dev := m.dev
	err := m.unavailableErr
	if state == stateUnavailable && err == nil {
		err = errors.New(m.unavailable)
		m.unavailableErr = err
	}
	m.mu.Unlock()
	switch state {
	case stateReady:
		return dev, nil, true
	case stateUnavailable:
		return nil, err, true
	default:
		return nil, nil, false
	}
}

// Get returns the shared device, creating it and waiting if necessary.
func (m *Manager) Get() (*Dev, error) {
	// Ensure creation has started and wait until Ready or Unavailable.
	m.Prepare()
	m.mu.Lock()
	defer m.mu.Unlock()
	for m.state == stateIdle || m.state == stateMaking {
		m.cond.Wait()
	}
	if m.state == stateReady {
		return m.dev, nil
	}
	return nil, errors.New(m.unavailable)
}

// Current returns the ready device without waiting, or nil if none is ready.
func (m *Manager) Current() *Dev {
	// Return the active device only when in the ready state.
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == stateReady {
		return m.dev
	}
	return nil
}

// Subscribe registers a listener for device loss and replacement events.
func (m *Manager) Subscribe(listener LossListener) {
	m.mu.Lock()
	m.listeners = append(m.listeners, listener)
	m.mu.Unlock()
}

// NotifyLost marks the given generation as lost, notifies listeners, and spawns a replacement.
func (m *Manager) NotifyLost(generation uint64, reason, message string) {
	// Only replace if the lost generation is still the active device.
	m.mu.Lock()
	if m.state != stateReady || m.dev == nil || m.dev.Generation != generation {
		m.mu.Unlock()
		return
	}
	m.dev.lost.Store(true)
	m.dev = nil
	m.state = stateMaking
	listeners := append([]LossListener(nil), m.listeners...)
	m.mu.Unlock()

	// Tell each listener of the loss, then make a replacement device.
	for _, l := range listeners {
		l.Lost(reason, message)
	}
	go m.makeAndPublish()
}

// Submits locks the shared queue-submission mutex and returns an unlock callback.
func (m *Manager) Submits() func() {
	m.submitsMu.Lock()
	return m.submitsMu.Unlock
}
