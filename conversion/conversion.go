package conversion

import "github.com/aperturerobotics/isojs/vm"

// Operation codes for restartable convert frames.
const (
	OpSub uint8 = iota
	OpMul
	OpDiv
	OpMod
	OpPow
	OpBitAnd
	OpBitOr
	OpBitXor
	OpShl
	OpShr
	OpUshr
	OpAdd
	OpLt
	OpGt
	OpLe
	OpGe
	OpArith
	OpEq
	OpNe
	OpNeg
	OpToNumber
	OpBitNot
	OpInc
	OpDec
	OpToStr
	OpGetElem
	OpSetElem
	OpDelElem
	OpDefineElem
	OpToKey
	OpIn
	OpJumpUnless
	OpAddLocal
	OpIncLocal
	OpWriteKey
	OpSubLocal
	OpGetElemOff
	OpSetElemOff
	OpPrepElemOff
	OpArithLocal
	OpGetElemLocal
	OpAddMul
	OpMulAdd
	OpSubMul
	OpMulSub
	OpDot2
	OpForLoopCmp
	OpForLoopInc
)

// Arith identifies a binary arithmetic or comparison operator.
type Arith uint8

const (
	ArithAdd Arith = iota
	ArithSub
	ArithMul
	ArithDiv
	ArithMod
	ArithLt
	ArithLe
	ArithGt
	ArithGe
	ArithStrictEq
	ArithStrictNe
)

// ArithCode returns the compact wire code for an Arith operator.
func ArithCode(a Arith) uint32 {
	if a > ArithStrictNe {
		return 0
	}
	return uint32(a)
}

// Meter aliases the VM step/fuel meter rewound across conversion replays.
type Meter = vm.Meter

// RequestKind classifies a conversion or getter-prefetch request from a restartable built-in.
type RequestKind uint8

const (
	ReqOne RequestKind = iota
	ReqList
	ReqRead
)

// ReadPair identifies a (receiver, propertyKey) getter read-ahead pair.
type ReadPair struct {
	Receiver vm.Value
	Key      vm.Atom
}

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

const maxConvertDepth = 16

// ConvertsByCall reports whether converting v with hint requires calling a program method
// (valueOf or toString) on v or on an element of an array.
func ConvertsByCall(m *vm.VM, v vm.Value, hint vm.Hint) bool {
	return convertsByCallAt(m, v, hint, 0)
}

func convertsByCallAt(m *vm.VM, v vm.Value, hint vm.Hint, depth int) bool {
	// Primitives and opaque values convert without invoking user methods.
	if v.Kind != vm.KindObj || depth >= maxConvertDepth {
		return false
	}
	o := m.Obj(v.Obj)
	if o == nil || o.Flags&vm.FlagOpaque != 0 {
		return false
	}

	// Check callable toString / valueOf methods on the object or prototype chain.
	toStr := m.GetObj(v.Obj, m.Atoms.Intern("toString"))
	valOf := m.GetObj(v.Obj, m.Atoms.Intern("valueOf"))
	if m.IsCallable(toStr) || m.IsCallable(valOf) {
		return true
	}

	// Arrays may indirectly call element conversions when stringified.
	if o.Kind == vm.ObjArray {
		for _, elem := range o.Items {
			if convertsByCallAt(m, elem, vm.HintString, depth+1) {
				return true
			}
		}
	}
	return false
}

// ToPrimitive converts v to a primitive value using ECMAScript OrdinaryToPrimitive rules.
func ToPrimitive(m *vm.VM, v vm.Value, hint vm.Hint) (vm.Value, error) {
	// Return primitives immediately without method lookup.
	if v.IsPrimitive() {
		return v, nil
	}
	o := m.Obj(v.Obj)
	if o != nil && o.Flags&vm.FlagOpaque != 0 {
		return m.StaticStr("[object Object]"), nil
	}

	// Order valueOf and toString according to hint.
	methods := [2]string{"valueOf", "toString"}
	if hint == vm.HintString {
		methods = [2]string{"toString", "valueOf"}
	}
	for _, name := range methods {
		fn := m.GetObj(v.Obj, m.Atoms.Intern(name))
		if !m.IsCallable(fn) {
			continue
		}
		res, err := m.Invoke(fn, v, nil)
		if err != nil {
			return vm.Undef(), err
		}
		if res.IsPrimitive() {
			return res, nil
		}
	}
	return vm.Undef(), m.ThrowTypeError("Cannot convert object to primitive value")
}

// StepKind classifies the outcome of a conversion step.
type StepKind uint8

const (
	// StepDone means the conversion finished and Step.Result holds the primitive.
	StepDone StepKind = iota
)

// Step is the outcome of a frame-level conversion.
type Step struct {
	Kind   StepKind
	Result vm.Value
}

// Convert converts v to a primitive with hint in the context of frame fr,
// returning a completed Step or an error.
func Convert(m *vm.VM, fr *vm.Frame, v vm.Value, hint vm.Hint) (Step, error) {
	// Convert directly and record the result in fr's first stack slot if provided.
	prim, err := ToPrimitive(m, v, hint)
	if err != nil {
		return Step{}, err
	}
	if fr != nil && fr.Base >= 0 && fr.Base < len(m.Stack) {
		m.Stack[fr.Base] = prim
	}
	return Step{Kind: StepDone, Result: prim}, nil
}

// Replayer runs a restartable built-in, rewinding VM fuel on replay so conversions
// are never double-charged.
type Replayer struct {
	answers []vm.Value
	cursor  int
	saved   Meter
}

// Next returns the next pre-recorded answer if available, else evaluates v via ToPrimitive.
func (r *Replayer) Next(m *vm.VM, v vm.Value, hint vm.Hint) (vm.Value, error) {
	// Replay previously recorded primitive answers in order.
	if r.cursor < len(r.answers) {
		ans := r.answers[r.cursor]
		r.cursor++
		if r.cursor == len(r.answers) {
			m.Host.Meter = r.saved
		}
		return ans, nil
	}
	ans, err := ToPrimitive(m, v, hint)
	if err != nil {
		return vm.Undef(), err
	}
	r.answers = append(r.answers, ans)
	r.cursor = len(r.answers)
	return ans, nil
}

// BeginReplay resets the replay cursor and snapshots the current VM meter.
func (r *Replayer) BeginReplay(m *vm.VM) {
	r.cursor = 0
	r.saved = m.Host.Meter
}
