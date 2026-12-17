package regex

import (
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Cache bounds. A generation holds cacheGenLen entries, so the cache keeps at
// most twice that many Regex values, as a rotation also clears the front
// slots; a pattern longer than cachePatternMax bytes is compiled every time,
// which bounds what the cache retains.
const (
	cacheGenLen     = 64
	cachePatternMax = 1024
	cacheFrontLen   = 64
)

// cacheKey is a pattern with the flags as the caller spelled them.
type cacheKey struct {
	pattern, flags string
}

// cacheEntry is one successful compile with its key, whose strings put
// cloned. An entry never changes after put builds it, so the front slots and
// both generations share it.
type cacheEntry struct {
	pattern, flags string
	re             *Regex
	canonical      string
}

// compileCache memoizes successful compiles process wide, as V8's RegExp
// compilation cache does, so a literal evaluated in a loop or a constructor
// called with the same pattern compiles once. A Regex never changes after
// newRegex returns and its matcher reuse is safe across goroutines, so every
// session shares the entries. Eviction is a two generation approximation of
// LRU: a hit in the old generation moves to the current one, and when the
// current generation fills it becomes the old one, dropping the previous old.
// Each call takes mu once.
//
// A literal passes the same constant string on every evaluation, so a lock
// free front of direct mapped slots, indexed by the address of the pattern's
// bytes, answers it without the lock or a hash of the key. A slot holds an
// entry pointer the generations already own, so filling it allocates
// nothing, and a hit compares the entry's key with the caller's, so a slot
// whose address was reused for other text simply misses.
type compileCache struct {
	front    [cacheFrontLen]atomic.Pointer[cacheEntry]
	mu       sync.Mutex
	cur, old map[cacheKey]*cacheEntry
}

// compiled is the process wide compile cache.
var compiled compileCache

// slot returns the front slot pattern's address maps to.
func (c *compileCache) slot(pattern string) *atomic.Pointer[cacheEntry] {
	a := uintptr(unsafe.Pointer(unsafe.StringData(pattern)))
	return &c.front[(a>>4)%cacheFrontLen]
}

// get returns the cached compile of pattern with flags.
func (c *compileCache) get(pattern, flags string) (*Regex, string, bool) {
	// Skip a pattern too long to cache, then try its front slot.
	if len(pattern) > cachePatternMax {
		return nil, "", false
	}
	slot := c.slot(pattern)
	if e := slot.Load(); e != nil && e.pattern == pattern && e.flags == flags {
		return e.re, e.canonical, true
	}

	// Look in the generations, filling the front slot on a hit.
	e := c.lookup(cacheKey{pattern, flags})
	if e == nil {
		return nil, "", false
	}
	slot.Store(e)
	return e.re, e.canonical, true
}

// lookup returns the entry for k from the current generation, or promotes
// it from the old one, or returns nil.
func (c *compileCache) lookup(k cacheKey) *cacheEntry {
	// Look in the current generation under the lock.
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.cur[k]; ok {
		return e
	}

	// Promote a hit from the old generation.
	e, ok := c.old[k]
	if !ok {
		return nil
	}
	delete(c.old, k)
	c.insert(k, e)
	return e
}

// put remembers a successful compile, copying the key strings so the cache
// never pins the larger source text a pattern was sliced from.
func (c *compileCache) put(pattern, flags string, re *Regex, canonical string) {
	// Skip a pattern too long to cache, then insert under the lock.
	if len(pattern) > cachePatternMax {
		return
	}
	k := cacheKey{strings.Clone(pattern), strings.Clone(flags)}
	e := &cacheEntry{pattern: k.pattern, flags: k.flags, re: re, canonical: canonical}
	c.mu.Lock()
	c.insert(k, e)
	c.mu.Unlock()
	c.slot(pattern).Store(e)
}

// insert adds e to the current generation, rotating generations when it is
// full. The caller holds mu.
func (c *compileCache) insert(k cacheKey, e *cacheEntry) {
	if len(c.cur) >= cacheGenLen {
		c.old, c.cur = c.cur, nil
		c.clearFront()
	}
	if c.cur == nil {
		c.cur = make(map[cacheKey]*cacheEntry, cacheGenLen)
	}
	c.cur[k] = e
}

// clearFront empties the front slots when a rotation drops the old
// generation, so no slot keeps a dropped entry alive. A get that looked its
// entry up before the rotation may store it again after; that entry is still
// a correct compile, and the next rotation clears it.
func (c *compileCache) clearFront() {
	for i := range c.front {
		c.front[i].Store(nil)
	}
}
