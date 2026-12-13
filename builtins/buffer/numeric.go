package buffer

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/vm"
)

type numKind uint8

const (
	numU numKind = iota
	numI
	numF
	numBigU
	numBigI
)

type numericSpec struct {
	name   string
	write  bool
	kind   numKind
	width  int // 0 means width comes from the byteLength argument (1..6)
	little bool
}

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

func registerNumeric(v *vm.VM, proto vm.Id) {
	// Register all 62 numeric read/write methods tagged with their spec index.
	for i, spec := range numericSpecs {
		f := v.NativeFunction(spec.name, 2, bNumeric, vm.NumVal(float64(i)))
		v.DefineHidden(proto, v.Atoms.Intern(spec.name), f)
	}
}

func offsetArg(v *vm.VM, val vm.Value, bufLen, width int) (int, error) {
	// Validate offset is an integer within [0, bufLen - width].
	n := 0.0
	if !val.IsUndef() {
		if val.Kind != vm.KindNum {
			return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"offset\" argument must be of type number. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
		}
		n = val.Num
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"offset\" is out of range. It must be an integer. Received %s", vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	if bufLen < width {
		return 0, nodeError(v, "RangeError", "Attempt to access memory outside buffer bounds", "ERR_BUFFER_OUT_OF_BOUNDS")
	}
	maxOff := bufLen - width
	if n < 0 || n > float64(maxOff) {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"offset\" is out of range. It must be >= 0 and <= %d. Received %s", maxOff, vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	return int(n), nil
}

func byteLengthArg(v *vm.VM, val vm.Value) (int, error) {
	// Validate variable-width byteLength in [1, 6].
	if val.Kind != vm.KindNum {
		return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"byteLength\" argument must be of type number. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
	}
	n := val.Num
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 1 || n > 6 {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"byteLength\" is out of range. It must be >= 1 and <= 6. Received %s", vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	return int(n), nil
}

func bigWriteValue(v *vm.VM, val vm.Value, signed bool) (uint64, error) {
	// Validate a BigInt value for writeBigInt64*/writeBigUInt64*.
	if val.Kind != vm.KindBig {
		return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"value\" argument must be of type bigint. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
	}
	n := v.BigOf(val).Int()
	if signed {
		if n.IsInt64() {
			return uint64(n.Int64()), nil
		}
	} else {
		if n.IsUint64() {
			return n.Uint64(), nil
		}
	}

	// Format out-of-range BigInt with underscore grouping past 2^32.
	rng := ">= 0n and < 2n ** 64n"
	if signed {
		rng = ">= -(2n ** 63n) and < 2n ** 63n"
	}
	text := n.Text(10)
	sign := ""
	digits := text
	if strings.HasPrefix(digits, "-") {
		sign = "-"
		digits = digits[1:]
	}

	// Group decimal digits by threes when |n| > 2^32.
	group := new(big.Int).Abs(n).Cmp(new(big.Int).SetUint64(1<<32)) > 0
	var b strings.Builder
	for i := 0; i < len(digits); i++ {
		if group && i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('_')
		}
		b.WriteByte(digits[i])
	}
	return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"value\" is out of range. It must be %s. Received %s%sn", rng, sign, b.String()), "ERR_OUT_OF_RANGE")
}

func intWriteValue(v *vm.VM, val vm.Value, width int, signed bool) (uint64, error) {
	// Validate an integer numeric argument fits in width bytes (signed or unsigned).
	if val.Kind != vm.KindNum {
		return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"value\" argument must be of type number. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
	}
	n := val.Num
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"value\" is out of range. It must be an integer. Received %s", vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	bits := uint(width * 8)
	var lo, hi float64
	if signed {
		half := float64(int64(1) << (bits - 1))
		lo, hi = -half, half-1
	} else {
		lo, hi = 0, float64((uint64(1)<<bits)-1)
	}
	if n < lo || n > hi {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"value\" is out of range. It must be >= %.0f and <= %.0f. Received %s", lo, hi, vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	return uint64(int64(n)), nil
}

func bNumeric(v *vm.VM, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
	// Look up the numeric method specification from the callee's tag.
	spec := numericSpecs[int(v.CalleeData(callee).Num)]
	bd, err := thisBuf(v, this, spec.name)
	if err != nil {
		return vm.UndefVal(), err
	}
	data := bd.Slice()

	if spec.write {
		return execWrite(v, data, spec, args)
	}
	return execRead(v, data, spec, args)
}

func execRead(v *vm.VM, data []byte, spec numericSpec, args []vm.Value) (vm.Value, error) {
	// Resolve width and offset, then decode bytes according to spec.kind and endianness.
	width := spec.width
	if width == 0 {
		w, err := byteLengthArg(v, vm.Arg(args, 1))
		if err != nil {
			return vm.UndefVal(), err
		}
		width = w
	}
	off, err := offsetArg(v, vm.Arg(args, 0), len(data), width)
	if err != nil {
		return vm.UndefVal(), err
	}
	seg := data[off : off+width]

	switch spec.kind {
	case numF:
		if width == 4 {
			var bits uint32
			if spec.little {
				bits = binary.LittleEndian.Uint32(seg)
			} else {
				bits = binary.BigEndian.Uint32(seg)
			}
			return vm.NumVal(float64(math.Float32frombits(bits))), nil
		}
		var bits uint64
		if spec.little {
			bits = binary.LittleEndian.Uint64(seg)
		} else {
			bits = binary.BigEndian.Uint64(seg)
		}
		return vm.NumVal(math.Float64frombits(bits)), nil
	case numBigU, numBigI:
		var bits uint64
		if spec.little {
			bits = binary.LittleEndian.Uint64(seg)
		} else {
			bits = binary.BigEndian.Uint64(seg)
		}
		if spec.kind == numBigI {
			return bigint.BigSmall(v, int64(bits)), nil
		}
		return bigint.BigVal(v, new(big.Int).SetUint64(bits)), nil
	default:
		u := readUintN(seg, spec.little)
		if spec.kind == numI {
			shift := uint(64 - width*8)
			return vm.NumVal(float64(int64(u<<shift) >> shift)), nil
		}
		return vm.NumVal(float64(u)), nil
	}
}

func execWrite(v *vm.VM, data []byte, spec numericSpec, args []vm.Value) (vm.Value, error) {
	// Validate value, width, and offset, write bytes, and return offset + width.
	width := spec.width
	offIdx := 1
	if width == 0 {
		w, err := byteLengthArg(v, vm.Arg(args, 2))
		if err != nil {
			return vm.UndefVal(), err
		}
		width = w
	}

	var raw uint64
	var fval float64
	switch spec.kind {
	case numBigI, numBigU:
		u, err := bigWriteValue(v, vm.Arg(args, 0), spec.kind == numBigI)
		if err != nil {
			return vm.UndefVal(), err
		}
		raw = u
	case numF:
		val := vm.Arg(args, 0)
		if val.Kind != vm.KindNum {
			return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"value\" argument must be of type number. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
		}
		fval = val.Num
	default:
		u, err := intWriteValue(v, vm.Arg(args, 0), width, spec.kind == numI)
		if err != nil {
			return vm.UndefVal(), err
		}
		raw = u
	}

	off, err := offsetArg(v, vm.Arg(args, offIdx), len(data), width)
	if err != nil {
		return vm.UndefVal(), err
	}
	seg := data[off : off+width]

	switch spec.kind {
	case numF:
		if width == 4 {
			bits := math.Float32bits(float32(fval))
			if spec.little {
				binary.LittleEndian.PutUint32(seg, bits)
			} else {
				binary.BigEndian.PutUint32(seg, bits)
			}
		} else {
			bits := math.Float64bits(fval)
			if spec.little {
				binary.LittleEndian.PutUint64(seg, bits)
			} else {
				binary.BigEndian.PutUint64(seg, bits)
			}
		}
	case numBigI, numBigU:
		if spec.little {
			binary.LittleEndian.PutUint64(seg, raw)
		} else {
			binary.BigEndian.PutUint64(seg, raw)
		}
	default:
		writeUintN(seg, raw, spec.little)
	}
	return vm.NumVal(float64(off + width)), nil
}

func readUintN(seg []byte, little bool) uint64 {
	// Assemble a 1..6 byte unsigned integer in little- or big-endian order.
	var u uint64
	if little {
		for i := len(seg) - 1; i >= 0; i-- {
			u = (u << 8) | uint64(seg[i])
		}
		return u
	}
	for _, b := range seg {
		u = (u << 8) | uint64(b)
	}
	return u
}

func writeUintN(seg []byte, val uint64, little bool) {
	if little {
		for i := range seg {
			seg[i] = byte(val >> (8 * i))
		}
		return
	}
	for i := len(seg) - 1; i >= 0; i-- {
		seg[i] = byte(val)
		val >>= 8
	}
}
