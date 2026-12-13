package conversion

import "github.com/aperturerobotics/isojs/vm"

// Request describes a conversion or property-read request recorded during a restartable run.
type Request struct {
	// Kind says what the request asks for.
	Kind RequestKind
	// Val is the value to convert for a single value request.
	Val vm.Value
	// Hint is the conversion hint for a single value request.
	Hint vm.Hint
	// Values lists the values to convert for a list request.
	Values []vm.Value
	// Hints lists the conversion hints matching Values.
	Hints []vm.Hint
	// Coerce reports whether the conversion should coerce its result.
	Coerce bool
	// Reads lists the getter reads to prefetch for a read request.
	Reads []ReadPair
}
