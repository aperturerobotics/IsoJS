package vm

// BytesView describes an ArrayBuffer, DataView, or typed array over a storage object.
type BytesView struct {
	// Store is the ObjStorage object holding the bytes.
	Store Id
	// Start is the byte offset of the view within the storage.
	Start int
	// Len is the element count (the byte count for ArrayBuffer and DataView).
	Len int
	// Buffer marks a Node Buffer rather than a plain Uint8Array.
	Buffer bool
	// Elem is the element code of the view kind.
	Elem uint8

	// buf caches the store's bytes for the element reads and writes, which
	// otherwise load the store object and assert its payload on every
	// access. A store's slice never changes after NewStorage, and the view
	// keeps its store alive, so the cache stays valid for the view's life.
	// It fills on first use, so views built outside the vm package and
	// views a snapshot restores need no setup.
	buf []byte
}

// storage returns the bytes of b's store, filling the cache on first use.
func (b *BytesView) storage(h *Heap) []byte {
	// An empty store leaves the cache nil and reloads, which costs only
	// the views that can hold no element.
	if b.buf == nil {
		b.buf = h.Get(b.Store).Storage()
	}
	return b.buf
}
