package sessions

import (
	"unsafe"
)

// ObjIds assigns ABA-safe monotonic identities to live heap objects within a VM.
type ObjIds struct {
	next uint64
	m    map[ObjID]uint64
}

// NewObjIds initializes an ObjIds map starting at ID 1.
func NewObjIds() *ObjIds {
	return &ObjIds{next: 1}
}

// GetOrAssign returns the existing identity for id or assigns the next non-zero ID.
func (o *ObjIds) GetOrAssign(id ObjID) uint64 {
	// Return the id's existing identity when there is one.
	if assigned, ok := o.m[id]; ok {
		return assigned
	}

	// Hand out the next id, wrapping past zero so zero never names an object.
	assigned := o.next
	o.next++
	if o.next == 0 {
		o.next = 1
	}
	if o.m == nil {
		o.m = make(map[ObjID]uint64)
	}
	o.m[id] = assigned
	return assigned
}

// Forget removes a swept heap slot's identity so future reuse gets a fresh ID.
func (o *ObjIds) Forget(id ObjID) {
	delete(o.m, id)
}

// TableBytes returns approximate bytes used by the ObjIds map.
func (o *ObjIds) TableBytes() int {
	return int(unsafe.Sizeof(*o)) + len(o.m)*objIDEntryBytes
}
