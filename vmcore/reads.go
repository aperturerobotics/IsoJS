package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// Reads holds the program getters built-ins read ahead, the getters a
// WithReads round met that are not read yet, and the first program accessor
// a built-in met with no read ahead to give.
type Reads struct {
	// Table holds values read ahead, by receiver and key.
	Table []ReadEntry
	// Missing holds the getters the current WithReads round met that are not
	// in Table yet, each once.
	Missing []MissingRead
	// Depth is the nesting of WithReads.
	Depth int
	// HasFault is set once a built-in outside WithReads reached a program
	// accessor; Fault is its key.
	HasFault bool
	// Fault is the key of the program accessor a built-in met, when HasFault is
	// set.
	Fault object.Atom
}

// takeFault clears the pending fault and returns it.
func (r *Reads) takeFault() Optional[object.Atom] {
	out := Optional[object.Atom]{Val: r.Fault, Ok: r.HasFault}
	r.Fault, r.HasFault = 0, false
	return out
}

// noteFault records that key's program accessor was met, keeping the first.
func (r *Reads) noteFault(key object.Atom) {
	if !r.HasFault {
		r.Fault, r.HasFault = key, true
	}
}

// lookup returns the read-ahead value of key for receiver.
func (r *Reads) lookup(vm *VM, receiver value.Value, key object.Atom) (value.Value, bool) {
	for _, e := range r.Table {
		if e.Key == key && vm.SameValue(e.Receiver, receiver) {
			return e.Value, true
		}
	}
	return value.Undef(), false
}
