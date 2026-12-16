package regex

import (
	"strings"
	"sync"
)

// Cache bounds. A generation holds cacheGenLen entries, so the cache keeps at
// most twice that many Regex values; a pattern longer than cachePatternMax
// bytes is compiled every time, which bounds what the cache retains.
const (
	cacheGenLen     = 64
	cachePatternMax = 1024
)

// cacheKey is a pattern with the flags as the caller spelled them.
type cacheKey struct {
	pattern, flags string
}

// cacheEntry is one successful compile.
type cacheEntry struct {
	re        *Regex
	canonical string
}

// compileCache memoizes successful compiles process wide, as V8's RegExp
// compilation cache does, so a literal evaluated in a loop or a constructor
// called with the same pattern compiles once. A Regex never changes after
// newRegex returns and its matcher reuse is safe across goroutines, so every
// session shares the entries. Eviction is a two generation approximation of
// LRU: a hit in the old generation moves to the current one, and when the
// current generation fills it becomes the old one, dropping the previous old.
// Each call takes mu once.
type compileCache struct {
	mu       sync.Mutex
	cur, old map[cacheKey]cacheEntry
}

// compiled is the process wide compile cache.
var compiled compileCache

// get returns the cached compile of pattern with flags.
func (c *compileCache) get(pattern, flags string) (*Regex, string, bool) {
	// Skip a pattern too long to cache, then look in the current generation.
	if len(pattern) > cachePatternMax {
		return nil, "", false
	}
	k := cacheKey{pattern, flags}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.cur[k]; ok {
		return e.re, e.canonical, true
	}

	// Promote a hit from the old generation.
	e, ok := c.old[k]
	if !ok {
		return nil, "", false
	}
	delete(c.old, k)
	c.insert(k, e)
	return e.re, e.canonical, true
}

// put remembers a successful compile, copying the key strings so the cache
// never pins the larger source text a pattern was sliced from.
func (c *compileCache) put(pattern, flags string, re *Regex, canonical string) {
	// Skip a pattern too long to cache, then insert under the lock.
	if len(pattern) > cachePatternMax {
		return
	}
	k := cacheKey{strings.Clone(pattern), strings.Clone(flags)}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.insert(k, cacheEntry{re: re, canonical: canonical})
}

// insert adds e to the current generation, rotating generations when it is
// full. The caller holds mu.
func (c *compileCache) insert(k cacheKey, e cacheEntry) {
	if len(c.cur) >= cacheGenLen {
		c.old, c.cur = c.cur, nil
	}
	if c.cur == nil {
		c.cur = make(map[cacheKey]cacheEntry, cacheGenLen)
	}
	c.cur[k] = e
}
