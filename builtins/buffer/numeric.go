package buffer

import (
	"math"
	"math/big"
	"strconv"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"

	"github.com/aperturerobotics/isojs/vm"
)

// numKind is how a numeric accessor reads its bytes.
type numKind uint8

const (
	numU numKind = iota
	numI
	numF
	numBigU
	numBigI
)

// numericSpec is one of the read and write accessors, as psychoscript's
// NUMERIC table lists them.
type numericSpec struct {
	name  string
	write bool
	kind  numKind
	// width is the byte width; 0 takes it from the byteLength argument.
	width  int
	little bool
}

// numericSpecs are the 62 accessors in psychoscript's NUMERIC order; an
// accessor's native data is its index here.
var numericSpecs = []numericSpec{
	{"readUInt8", false, numU, 1, true},
	{"readUint8", false, numU, 1, true},
	{"readInt8", false, numI, 1, true},
	{"readUInt16LE", false, numU, 2, true},
	{"readUint16LE", false, numU, 2, true},
	{"readUInt16BE", false, numU, 2, false},
	{"readUint16BE", false, numU, 2, false},
	{"readInt16LE", false, numI, 2, true},
	{"readInt16BE", false, numI, 2, false},
	{"readUInt32LE", false, numU, 4, true},
	{"readUint32LE", false, numU, 4, true},
	{"readUInt32BE", false, numU, 4, false},
	{"readUint32BE", false, numU, 4, false},
	{"readInt32LE", false, numI, 4, true},
	{"readInt32BE", false, numI, 4, false},
	{"readFloatLE", false, numF, 4, true},
	{"readFloatBE", false, numF, 4, false},
	{"readDoubleLE", false, numF, 8, true},
	{"readDoubleBE", false, numF, 8, false},
	{"readUIntLE", false, numU, 0, true},
	{"readUintLE", false, numU, 0, true},
	{"readUIntBE", false, numU, 0, false},
	{"readUintBE", false, numU, 0, false},
	{"readIntLE", false, numI, 0, true},
	{"readIntBE", false, numI, 0, false},
	{"readBigInt64LE", false, numBigI, 8, true},
	{"readBigInt64BE", false, numBigI, 8, false},
	{"readBigUInt64LE", false, numBigU, 8, true},
	{"readBigUint64LE", false, numBigU, 8, true},
	{"readBigUInt64BE", false, numBigU, 8, false},
	{"readBigUint64BE", false, numBigU, 8, false},
	{"writeUInt8", true, numU, 1, true},
	{"writeUint8", true, numU, 1, true},
	{"writeInt8", true, numI, 1, true},
	{"writeUInt16LE", true, numU, 2, true},
	{"writeUint16LE", true, numU, 2, true},
	{"writeUInt16BE", true, numU, 2, false},
	{"writeUint16BE", true, numU, 2, false},
	{"writeInt16LE", true, numI, 2, true},
	{"writeInt16BE", true, numI, 2, false},
	{"writeUInt32LE", true, numU, 4, true},
	{"writeUint32LE", true, numU, 4, true},
	{"writeUInt32BE", true, numU, 4, false},
	{"writeUint32BE", true, numU, 4, false},
	{"writeInt32LE", true, numI, 4, true},
	{"writeInt32BE", true, numI, 4, false},
	{"writeFloatLE", true, numF, 4, true},
	{"writeFloatBE", true, numF, 4, false},
	{"writeDoubleLE", true, numF, 8, true},
	{"writeDoubleBE", true, numF, 8, false},
	{"writeUIntLE", true, numU, 0, true},
	{"writeUintLE", true, numU, 0, true},
	{"writeUIntBE", true, numU, 0, false},
	{"writeUintBE", true, numU, 0, false},
	{"writeIntLE", true, numI, 0, true},
	{"writeIntBE", true, numI, 0, false},
	{"writeBigInt64LE", true, numBigI, 8, true},
	{"writeBigInt64BE", true, numBigI, 8, false},
	{"writeBigUInt64LE", true, numBigU, 8, true},
	{"writeBigUint64LE", true, numBigU, 8, true},
	{"writeBigUInt64BE", true, numBigU, 8, false},
	{"writeBigUint64BE", true, numBigU, 8, false},
}

// registerNumeric installs the numeric accessors on proto, hidden.
func registerNumeric(v *vm.VM, proto vm.Id) {
	for i, spec := range numericSpecs {
		f := v.NativeFunction(spec.name, 2, bNumeric, vm.NumVal(float64(i)))
		v.DefineHidden(proto, v.Atoms.Intern(spec.name), f)
	}
}

// bigValue reads a 64-bit write's BigInt, checked before the offset. An
// object is shown as its number read without calling program code.
func bigValue(v *vm.VM, val vm.Value, signed bool) (uint64, error) {
	// A value that is not a BigInt is refused, shown as its number when it is an object.
	if val.Kind != vm.KindBig {
		if val.Kind == vm.KindObj {
			n, err := jsbytes.BuiltinNumber(v, val)
			if err != nil {
				return 0, err
			}
			val = vm.NumVal(n)
		}
		return 0, nodeError(v, "TypeError", "The \"value\" argument must be of type bigint. Received "+received(v, val), "ERR_INVALID_ARG_TYPE")
	}
	n := v.BigOf(val).Int()
	if signed && n.IsInt64() {
		return uint64(n.Int64()), nil
	}
	if !signed && n.IsUint64() {
		return n.Uint64(), nil
	}
	rng := ">= 0n and < 2n ** 64n"
	if signed {
		rng = ">= -(2n ** 63n) and < 2n ** 63n"
	}

	// Past 2^32 either way Node groups the digits in threes.
	shown := n.Text(10)
	if new(big.Int).Abs(n).Cmp(big.NewInt(1<<32)) > 0 {
		shown = groupDigits(shown)
	}
	return 0, nodeError(v, "RangeError", "The value of \"value\" is out of range. It must be "+rng+". Received "+shown+"n", "ERR_OUT_OF_RANGE")
}

// offsetArg reads an accessor's offset: an integer from 0 to len-width.
func offsetArg(v *vm.VM, val vm.Value, n, width int) (int, error) {
	// Undefined is 0 and any other value that is not a number is refused.
	x := 0.0
	switch val.Kind {
	case vm.KindUndef:
	case vm.KindNum:
		x = val.Num
	default:
		return 0, nodeError(v, "TypeError", "The \"offset\" argument must be of type number. Received "+received(v, val), "ERR_INVALID_ARG_TYPE")
	}
	if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x {
		return 0, nodeError(v, "RangeError", "The value of \"offset\" is out of range. It must be an integer. Received "+vm.NumToString(x), "ERR_OUT_OF_RANGE")
	}
	if n < width {
		return 0, nodeError(v, "RangeError", "Attempt to access memory outside buffer bounds", "ERR_BUFFER_OUT_OF_BOUNDS")
	}
	if x < 0 || x > float64(n-width) {
		msg := "The value of \"offset\" is out of range. It must be >= 0 and <= " + strconv.Itoa(n-width) + ". Received " + vm.NumToString(x)
		return 0, nodeError(v, "RangeError", msg, "ERR_OUT_OF_RANGE")
	}
	return int(x), nil
}

// widthArg reads a variable accessor's byteLength: an integer from 1 to 6.
func widthArg(v *vm.VM, val vm.Value) (int, error) {
	if val.Kind == vm.KindNum && val.Num >= 1 && val.Num <= 6 && math.Trunc(val.Num) == val.Num {
		return int(val.Num), nil
	}
	shown := v.DescribeValue(val)
	if val.Kind == vm.KindNum {
		shown = vm.NumToString(val.Num)
	}
	return 0, nodeError(v, "RangeError", "The value of \"byteLength\" is out of range. It must be >= 1 and <= 6. Received "+shown, "ERR_OUT_OF_RANGE")
}

// bNumeric is every numeric accessor. The receiver's length counts its
// elements while the bytes are read and written by byte index, as
// psychoscript's bytes_ref get and put do: a byte past the end reads 0 and
// a write past it is dropped.
func bNumeric(v *vm.VM, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
	// Read the accessor and its receiver.
	spec := numericSpecs[int(v.CalleeData(callee).Num)]
	b, err := thisBuf(v, this, spec.name)
	if err != nil {
		return vm.UndefVal(), err
	}

	// A write's value comes before the offset and the width.
	value, offV, widthV := vm.UndefVal(), vm.Arg(args, 0), vm.Arg(args, 1)
	if spec.write {
		value, offV, widthV = vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	}

	// Check the width.
	width := spec.width
	if width == 0 {
		if width, err = widthArg(v, widthV); err != nil {
			return vm.UndefVal(), err
		}
	}

	// A BigInt write checks its value before the offset.
	isBig := spec.kind == numBigU || spec.kind == numBigI
	var bigBits uint64
	if spec.write && isBig {
		if bigBits, err = bigValue(v, value, spec.kind == numBigI); err != nil {
			return vm.UndefVal(), err
		}
	}

	// Check the offset, then read.
	offset, err := offsetArg(v, offV, b.Len, width)
	if err != nil {
		return vm.UndefVal(), err
	}
	data := b.Data(v)
	if !spec.write {
		return readNumeric(v, data, offset, width, spec), nil
	}

	// Write the value's bytes little endian, then in the accessor's order.
	var raw uint64
	switch {
	case isBig:
		raw = bigBits
	case value.Kind == vm.KindBig:
		return vm.UndefVal(), v.ThrowTypeError("Conversion from 'BigInt' to 'number' is not allowed.")
	default:
		x, err := v.ToNumber(value)
		if err != nil {
			return vm.UndefVal(), err
		}
		if raw, err = numericBits(v, x, width, spec.kind); err != nil {
			return vm.UndefVal(), err
		}
	}
	for i := range width {
		shift := i
		if !spec.little {
			shift = width - 1 - i
		}
		if at := offset + i; at < len(data) {
			data[at] = byte(raw >> (8 * shift))
		}
	}
	return vm.NumVal(float64(offset + width)), nil
}

// numericBits is the little-endian bits of number x written by a number
// accessor of width bytes. An integer outside the range, NaN included,
// throws; a fraction inside it is truncated.
func numericBits(v *vm.VM, x float64, width int, kind numKind) (uint64, error) {
	// A float is its IEEE bits.
	switch {
	case kind == numF && width == 4:
		return uint64(math.Float32bits(float32(x))), nil
	case kind == numF:
		return math.Float64bits(x), nil
	}
	bits := width * 8
	var lo, hi float64
	if kind == numI {
		half := float64(uint64(1) << (bits - 1))
		lo, hi = -half, half-1
	} else {
		lo, hi = 0, float64(uint64(1)<<bits)-1
	}
	if !(x >= lo && x <= hi) {
		var rng string
		switch {
		case width > 4 && kind == numU:
			rng = ">= 0 and < 2 ** " + strconv.Itoa(bits)
		case width > 4:
			bStr := strconv.Itoa(bits - 1)
			rng = ">= -(2 ** " + bStr + ") and < 2 ** " + bStr
		default:
			rng = ">= " + vm.NumToString(lo) + " and <= " + vm.NumToString(hi)
		}
		msg := "The value of \"value\" is out of range. It must be " + rng + ". Received " + vm.NumToString(x)
		return 0, nodeError(v, "RangeError", msg, "ERR_OUT_OF_RANGE")
	}
	return uint64(int64(math.Trunc(x))), nil
}

// readNumeric decodes width bytes of data at offset in spec's order.
func readNumeric(v *vm.VM, data []byte, offset, width int, spec numericSpec) vm.Value {
	// Gather the bytes little endian.
	var u uint64
	for i := range width {
		at := offset + i
		if !spec.little {
			at = offset + width - 1 - i
		}
		if at < len(data) {
			u |= uint64(data[at]) << (8 * i)
		}
	}
	switch spec.kind {
	case numF:
		if width == 4 {
			return vm.NumVal(float64(math.Float32frombits(uint32(u))))
		}
		return vm.NumVal(math.Float64frombits(u))
	case numBigI:
		return v.BigVal(vm.BigSmall(int64(u)))
	case numBigU:
		return v.BigVal(vm.BigUnsigned(u))
	case numI:
		shift := uint(64 - width*8)
		return vm.NumVal(float64(int64(u<<shift) >> shift))
	}
	return vm.NumVal(float64(u))
}
