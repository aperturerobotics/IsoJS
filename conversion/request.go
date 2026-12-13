package conversion

import "github.com/aperturerobotics/isojs/vm"

// Request describes a conversion or property-read request recorded during a restartable run.
type Request struct {
	Kind   RequestKind
	Val    vm.Value
	Hint   vm.Hint
	Values []vm.Value
	Hints  []vm.Hint
	Coerce bool
	Reads  []ReadPair
}
