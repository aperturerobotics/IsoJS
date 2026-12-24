package vm

// MapEntry stores a single entry inside an OrderedMap. It holds Key itself
// rather than its MapKey: a key's kind and numeric payload are derived from
// Key when probing, and only a string's or BigInt's text, which Key does not
// carry, is kept beside it. That keeps an entry at 88 bytes instead of 104.
type MapEntry struct {
	// Key is the entry's key.
	Key Value
	// Val is the entry's value.
	Val Value
	// text is the MapKey text of a string or BigInt key, and empty otherwise.
	text string
	// hash is the key's MapKey hash, kept so the owning OrderedMap grows its
	// index without rehashing keys.
	hash uint32
	// Deleted marks an entry that was removed but still holds its slot.
	Deleted bool
}

// bury marks e deleted and drops its key and value, leaving a tombstone.
func (e *MapEntry) bury() {
	e.Deleted = true
	e.Key, e.Val = UndefValue(), UndefValue()
}

// matches reports whether the live entry e holds key. The entry was stored
// with a MapKey derived from e.Key, so string and BigInt keys compare by
// text and every other kind by its canonical payload.
func (e *MapEntry) matches(key MapKey) bool {
	if e.Key.Kind != key.Kind {
		return false
	}
	if key.Kind == KindStr || key.Kind == KindBig {
		return e.text == key.Big
	}
	return CanonicalMapKey(e.Key).Bits == key.Bits
}
