package collector

// LazyStrGc defers allocating string collector state until the first mutable
// access, so short runs that never collect strings reserve nothing. Until
// then it reads as an idle collector.
type LazyStrGc struct {
	gc *StrGc
}

// NewLazyStrGc returns an uninitialized LazyStrGc.
func NewLazyStrGc() LazyStrGc {
	return LazyStrGc{}
}

// IsInit reports whether the collector state has been allocated.
func (l *LazyStrGc) IsInit() bool {
	return l.gc != nil
}

// GetMut returns the collector state, or nil when it has not been allocated.
func (l *LazyStrGc) GetMut() *StrGc {
	return l.gc
}

// Deref returns the collector state for reading. Before initialization it
// returns a shared idle StrGc that callers must not modify.
func (l *LazyStrGc) Deref() *StrGc {
	if l.gc == nil {
		return idleStrGc
	}
	return l.gc
}

// DerefMut returns the collector state for writing, allocating it on first use.
func (l *LazyStrGc) DerefMut() *StrGc {
	if l.gc == nil {
		l.gc = NewStrGc()
	}
	return l.gc
}

// TableBytes returns the bytes reserved by the collector state, or 0 when uninitialized.
func (l *LazyStrGc) TableBytes() int {
	if l.gc == nil {
		return 0
	}
	return l.gc.TableBytes()
}

// TakeReused drains the count of string slots reused since the last heap
// charge without initializing the collector state.
func (l *LazyStrGc) TakeReused() int {
	// Fast-path uninitialized state without allocating StrGc.
	if l.gc == nil {
		return 0
	}
	n := l.gc.Reused
	l.gc.Reused = 0
	return n
}

// BufsFreeLen returns the free string slots without initializing the collector state.
func (l *LazyStrGc) BufsFreeLen() int {
	if l.gc == nil {
		return 0
	}
	return l.gc.BufsFreeLen()
}

// AtomFreeLen returns the free atom slots without initializing the collector state.
func (l *LazyStrGc) AtomFreeLen() int {
	if l.gc == nil {
		return 0
	}
	return l.gc.AtomFreeLen()
}

// Clone returns a deep copy; an uninitialized LazyStrGc clones to another uninitialized one.
func (l *LazyStrGc) Clone() LazyStrGc {
	if l.gc == nil {
		return LazyStrGc{}
	}
	return LazyStrGc{gc: l.gc.Clone()}
}
