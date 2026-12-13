package collector

// WeakEntry stores an entry in a WeakMap or WeakSet with a monotonic logical position.
type WeakEntry struct {
	Key  Id
	Val  Value
	Live bool
	Pos  uint64
}
