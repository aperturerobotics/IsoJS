package vm

// CombState holds the shared settlement state for Promise.all,
// Promise.allSettled, Promise.any, and Promise.race combinators, carved from
// Heap.combSlab so each combinator call avoids a standalone Go heap allocation.
type CombState struct {
	// Kind selects the combinator semantics (all, allSettled, any, race).
	Kind CombKind
	// Out is the derived promise settled by this combinator.
	Out Id
	// Results collects settled input values or reasons by input index.
	Results []Value
	// Remaining counts how many inputs have not yet settled.
	Remaining int
	// AnyReject builds the AggregateError for CombAny when all inputs reject.
	AnyReject func(*Vm, []Value) Value
}

// TraceRefs passes the result promise and the gathered results to the GC marker.
func (s *CombState) TraceRefs(visit func(Value)) {
	visit(ObjVal(s.Out))
	for _, x := range s.Results {
		visit(x)
	}
}

// SettleInput settles one input of the combinator directly from ReactionComb
// without per-input closures or throwaway derived promises.
func (s *CombState) SettleInput(v *Vm, index uint32, outcome Res) {
	// Match the NativeFuel each settling handler spent before ReactionComb.
	v.Fuel(NativeFuel)
	i := int(index)

	// Handle input rejection according to combinator kind.
	if outcome.IsErr {
		reason := outcome.Err
		if s.Kind != CombAll {
			v.ReceiveHostFailure(reason)
		}
		switch s.Kind {
		case CombAll, CombRace:
			v.Reject(s.Out, reason)
		case CombAllSettled:
			o := v.NewPlain()
			v.Define(o, v.Names.Status, v.StaticStr("rejected"))
			v.Define(o, v.Names.Reason, reason)
			s.Results[i] = ObjVal(o)
			s.Remaining--
			if s.Remaining == 0 {
				v.Fulfill(s.Out, v.NewArray(s.Results))
			}
		case CombAny:
			s.Results[i] = reason
			s.Remaining--
			if s.Remaining == 0 {
				v.Reject(s.Out, s.AnyReject(v, s.Results))
			}
		}
		return
	}

	// Handle input fulfillment according to combinator kind.
	val := outcome.Value
	switch s.Kind {
	case CombAll:
		s.Results[i] = val
		s.Remaining--
		if s.Remaining == 0 {
			v.Fulfill(s.Out, v.NewArray(s.Results))
		}
	case CombAllSettled:
		o := v.NewPlain()
		v.Define(o, v.Names.Status, v.StaticStr("fulfilled"))
		v.Define(o, v.Names.Value, val)
		s.Results[i] = ObjVal(o)
		s.Remaining--
		if s.Remaining == 0 {
			v.Fulfill(s.Out, v.NewArray(s.Results))
		}
	case CombAny, CombRace:
		v.Fulfill(s.Out, val)
	}
}

// _ is a type assertion
var (
	_ PromiseCombinator = (*CombState)(nil)
)
