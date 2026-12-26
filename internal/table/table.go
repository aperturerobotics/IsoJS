// Package table looks up keys in sorted static tables. Generated data that a
// program reads by key is written as a []Entry literal sorted by Key, which
// the Go linker lays out as read only data, instead of a map literal, which
// the package's init builds by hashing every entry at each program start.
package table

import "cmp"

// Entry is one key and its value.
type Entry[K cmp.Ordered, V any] struct {
	// Key orders the table.
	Key K
	// Val is the value Find returns for Key.
	Val V
}

// Find returns the value for key in t, which must be sorted by Key with no
// key repeated. All NaNs compare equal and sort before numeric keys.
func Find[K cmp.Ordered, V any](t []Entry[K, V], key K) (V, bool) {
	// Find the first entry whose key is not less than the target.
	lo, hi := 0, len(t)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if cmp.Less(t[mid].Key, key) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(t) && cmp.Compare(t[lo].Key, key) == 0 {
		return t[lo].Val, true
	}
	var zero V
	return zero, false
}

// Get returns the value for key in t, or the zero value when t lacks key.
func Get[K cmp.Ordered, V any](t []Entry[K, V], key K) V {
	v, _ := Find(t, key)
	return v
}

// Sorted reports whether t is sorted by Key with no key repeated, for tests
// of generated tables.
func Sorted[K cmp.Ordered, V any](t []Entry[K, V]) bool {
	for i := 1; i < len(t); i++ {
		if !cmp.Less(t[i-1].Key, t[i].Key) {
			return false
		}
	}
	return true
}
