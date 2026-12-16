package conversion

import "github.com/aperturerobotics/isojs/vm"

// Operation codes for restartable convert frames.
const (
	// OpSub is the frame code of subtraction.
	OpSub uint8 = iota
	// OpMul is the frame code of multiplication.
	OpMul
	// OpDiv is the frame code of division.
	OpDiv
	// OpMod is the frame code of remainder.
	OpMod
	// OpPow is the frame code of exponentiation.
	OpPow
	// OpBitAnd is the frame code of bitwise AND.
	OpBitAnd
	// OpBitOr is the frame code of bitwise OR.
	OpBitOr
	// OpBitXor is the frame code of bitwise XOR.
	OpBitXor
	// OpShl is the frame code of left shift.
	OpShl
	// OpShr is the frame code of signed right shift.
	OpShr
	// OpUshr is the frame code of unsigned right shift.
	OpUshr
	// OpAdd is the frame code of addition.
	OpAdd
	// OpLt is the frame code of less than.
	OpLt
	// OpGt is the frame code of greater than.
	OpGt
	// OpLe is the frame code of less than or equal.
	OpLe
	// OpGe is the frame code of greater than or equal.
	OpGe
	// OpArith is the frame code of an arithmetic operator named by an Arith code.
	OpArith
	// OpEq is the frame code of loose equality.
	OpEq
	// OpNe is the frame code of loose inequality.
	OpNe
	// OpNeg is the frame code of negation.
	OpNeg
	// OpToNumber is the frame code of conversion to a number.
	OpToNumber
	// OpBitNot is the frame code of bitwise NOT.
	OpBitNot
	// OpInc is the frame code of increment.
	OpInc
	// OpDec is the frame code of decrement.
	OpDec
	// OpToStr is the frame code of conversion to a string.
	OpToStr
	// OpGetElem is the frame code of an element read.
	OpGetElem
	// OpSetElem is the frame code of an element write.
	OpSetElem
	// OpDelElem is the frame code of an element delete.
	OpDelElem
	// OpDefineElem is the frame code of an element definition.
	OpDefineElem
	// OpToKey is the frame code of conversion to a property key.
	OpToKey
	// OpIn is the frame code of the in operator.
	OpIn
	// OpJumpUnless is the frame code of a conditional jump.
	OpJumpUnless
	// OpAddLocal is the frame code of adding into a local.
	OpAddLocal
	// OpIncLocal is the frame code of incrementing a local.
	OpIncLocal
	// OpWriteKey is the frame code of writing a property key.
	OpWriteKey
	// OpSubLocal is the frame code of subtracting from a local.
	OpSubLocal
	// OpGetElemOff is the frame code of an element read at an offset.
	OpGetElemOff
	// OpSetElemOff is the frame code of an element write at an offset.
	OpSetElemOff
	// OpPrepElemOff is the frame code of preparing an element at an offset.
	OpPrepElemOff
	// OpArithLocal is the frame code of arithmetic into a local.
	OpArithLocal
	// OpGetElemLocal is the frame code of an element read through a local index.
	OpGetElemLocal
	// OpAddMul is the frame code of a fused add and multiply.
	OpAddMul
	// OpMulAdd is the frame code of a fused multiply and add.
	OpMulAdd
	// OpSubMul is the frame code of a fused subtract and multiply.
	OpSubMul
	// OpMulSub is the frame code of a fused multiply and subtract.
	OpMulSub
	// OpDot2 is the frame code of the two term sum of products.
	OpDot2
	// OpForLoopCmp is the frame code of a for loop comparison.
	OpForLoopCmp
	// OpForLoopInc is the frame code of a for loop increment.
	OpForLoopInc
)

// Arith identifies a binary arithmetic or comparison operator.
type Arith uint8

const (
	// ArithAdd is the addition operator.
	ArithAdd Arith = iota
	// ArithSub is the subtraction operator.
	ArithSub
	// ArithMul is the multiplication operator.
	ArithMul
	// ArithDiv is the division operator.
	ArithDiv
	// ArithMod is the remainder operator.
	ArithMod
	// ArithLt is the less than comparison.
	ArithLt
	// ArithLe is the less than or equal comparison.
	ArithLe
	// ArithGt is the greater than comparison.
	ArithGt
	// ArithGe is the greater than or equal comparison.
	ArithGe
	// ArithStrictEq is the strict equality comparison.
	ArithStrictEq
	// ArithStrictNe is the strict inequality comparison.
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
	// ReqOne asks for the conversion of one value.
	ReqOne RequestKind = iota
	// ReqList asks for the conversion of a list of values.
	ReqList
	// ReqRead asks for the prefetch of getter reads.
	ReqRead
)

// ReadPair identifies a (receiver, propertyKey) getter read-ahead pair.
type ReadPair struct {
	// Receiver is the object whose property is read.
	Receiver vm.Value
	// Key is the property name to read.
	Key vm.Atom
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
	o := m.Obj(v.Obj())
	if o == nil || o.Flags&vm.FlagOpaque != 0 {
		return false
	}

	// Check callable toString / valueOf methods on the object or prototype chain.
	toStr := m.GetObj(v.Obj(), m.Atoms.Intern("toString"))
	valOf := m.GetObj(v.Obj(), m.Atoms.Intern("valueOf"))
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
	o := m.Obj(v.Obj())
	if o != nil && o.Flags&vm.FlagOpaque != 0 {
		return m.StaticStr("[object Object]"), nil
	}

	// Order valueOf and toString according to hint.
	methods := [2]string{"valueOf", "toString"}
	if hint == vm.HintString {
		methods = [2]string{"toString", "valueOf"}
	}
	for _, name := range methods {
		fn := m.GetObj(v.Obj(), m.Atoms.Intern(name))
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
