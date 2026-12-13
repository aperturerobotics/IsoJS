// Package buffer implements Node.js Buffer semantics, encodings, and binary operations.
package buffer

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/vm"
)

type encoding uint8

const (
	encUTF8 encoding = iota
	encHex
	encBase64
	encBase64URL
	encLatin1
	encASCII
	encUTF16LE
)

func encodingOf(name string) (encoding, bool) {
	// Match Node.js case-insensitive encoding aliases.
	switch strings.ToLower(name) {
	case "utf8", "utf-8":
		return encUTF8, true
	case "hex":
		return encHex, true
	case "base64":
		return encBase64, true
	case "base64url":
		return encBase64URL, true
	case "latin1", "binary":
		return encLatin1, true
	case "ascii":
		return encASCII, true
	case "ucs2", "ucs-2", "utf16le", "utf-16le":
		return encUTF16LE, true
	default:
		return encUTF8, false
	}
}

func received(v *vm.VM, val vm.Value) string {
	// Format a received argument for Node-style error messages.
	switch val.Kind {
	case vm.KindUndef, vm.KindUninit:
		return "undefined"
	case vm.KindNull:
		return "null"
	case vm.KindBool:
		if val.Bool {
			return "type boolean (true)"
		}
		return "type boolean (false)"
	case vm.KindNum:
		return fmt.Sprintf("type number (%s)", vm.NumToString(val.Num))
	case vm.KindStr:
		s := v.Text(val.Str)
		if len(s) > 28 {
			s = s[:25] + "..."
		}
		return fmt.Sprintf("type string (%s)", vm.QuoteString(s))
	case vm.KindBig:
		return fmt.Sprintf("type bigint (%sn)", v.BigOf(val).Int().Text(10))
	case vm.KindObj:
		return "an instance of Object"
	default:
		return "undefined"
	}
}

func parseEncoding(v *vm.VM, val vm.Value) (encoding, error) {
	// Default undefined or empty string to UTF-8; reject unknown encoding names.
	if val.IsUndef() {
		return encUTF8, nil
	}
	s, err := v.ToString(val)
	if err != nil {
		return encUTF8, err
	}
	if s == "" {
		return encUTF8, nil
	}
	enc, ok := encodingOf(s)
	if !ok {
		return encUTF8, nodeError(v, "TypeError", fmt.Sprintf("Unknown encoding: %s", s), "ERR_UNKNOWN_ENCODING")
	}
	return enc, nil
}

func encodeText(s string, enc encoding) []byte {
	// Convert Go UTF-8 string into bytes under the requested Node encoding.
	switch enc {
	case encUTF8:
		return []byte(s)
	case encHex:
		out := make([]byte, 0, len(s)/2)
		for i := 0; i+1 < len(s); i += 2 {
			hi, ok1 := hexVal(s[i])
			lo, ok2 := hexVal(s[i+1])
			if !ok1 || !ok2 {
				break
			}
			out = append(out, (hi<<4)|lo)
		}
		return out
	case encBase64, encBase64URL:
		return vm.Base64DecodeNode(s)
	case encLatin1, encASCII:
		units := utf16.Encode([]rune(s))
		out := make([]byte, len(units))
		for i, u := range units {
			out[i] = byte(u)
		}
		return out
	case encUTF16LE:
		units := utf16.Encode([]rune(s))
		out := make([]byte, len(units)*2)
		for i, u := range units {
			binary.LittleEndian.PutUint16(out[i*2:], u)
		}
		return out
	default:
		return []byte(s)
	}
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func decodeBytes(data []byte, enc encoding) string {
	// Decode raw bytes into a UTF-8 Go string under the requested Node encoding.
	switch enc {
	case encUTF8:
		return decodeUTF8(data)
	case encHex:
		return vm.HexEncode(data)
	case encBase64:
		return vm.Base64Encode(data, false, true)
	case encBase64URL:
		return vm.Base64Encode(data, true, false)
	case encLatin1:
		var b strings.Builder
		b.Grow(len(data))
		for _, c := range data {
			b.WriteRune(rune(c))
		}
		return b.String()
	case encASCII:
		var b strings.Builder
		b.Grow(len(data))
		for _, c := range data {
			b.WriteByte(c & 0x7f)
		}
		return b.String()
	case encUTF16LE:
		n := len(data) / 2
		units := make([]uint16, n)
		for i := 0; i < n; i++ {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		return string(utf16.Decode(units))
	default:
		return string(data)
	}
}

// decodeUTF8 decodes data as UTF-8, replacing each invalid byte with U+FFFD
// rather than collapsing a run of invalid bytes into a single replacement.
func decodeUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	b.Grow(len(data))
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

// nodeError builds a Node.js-style TypeError or RangeError carrying an error code.
func nodeError(v *vm.VM, name, msg, code string) error {
	proto := v.Realm.TypeErrorProto
	if name == "RangeError" {
		proto = v.Realm.RangeErrorProto
	}
	errVal := v.MakeError(proto, msg)
	v.Define(errVal.Obj, v.Atoms.Intern("code"), v.StrVal(code))
	return v.Throw(errVal)
}

// Setup installs the Buffer constructor, static methods, and Buffer.prototype in v.
func Setup(v *vm.VM) {
	// Create Buffer.prototype inheriting from Uint8Array.prototype and register the constructor.
	proto := v.Plain(v.Realm.BytesProtos[vm.BytesElemUint8])
	v.Realm.BufferProto = proto
	ctor := v.Ctor("Buffer", 2, bufferCall, proto, vm.UndefVal())

	// Register Buffer static methods and poolSize.
	v.Methods(ctor.Obj, []vm.MethodSpec{
		{Name: "of", Length: 0, Fn: bufferOf},
		{Name: "copyBytesFrom", Length: 3, Fn: bufferCopyBytesFrom},
		{Name: "from", Length: 3, Fn: bufferFrom},
		{Name: "alloc", Length: 3, Fn: bufferAlloc},
		{Name: "allocUnsafe", Length: 1, Fn: bufferAllocUnsafe},
		{Name: "allocUnsafeSlow", Length: 1, Fn: bufferAllocUnsafe},
		{Name: "byteLength", Length: 2, Fn: bufferByteLength},
		{Name: "concat", Length: 2, Fn: bufferConcat},
		{Name: "isBuffer", Length: 1, Fn: bufferIsBuffer},
		{Name: "isEncoding", Length: 1, Fn: bufferIsEncoding},
		{Name: "compare", Length: 2, Fn: bufferCompare},
	})
	v.DefineHidden(ctor.Obj, v.Atoms.Intern("poolSize"), vm.NumVal(8192))

	// Register Buffer.prototype core methods, swap helpers, and numeric accessors.
	v.Methods(proto, []vm.MethodSpec{
		{Name: "toString", Length: 3, Fn: bToString},
		{Name: "toJSON", Length: 0, Fn: bToJSON},
		{Name: "slice", Length: 2, Fn: bSlice},
		{Name: "subarray", Length: 2, Fn: bSlice},
		{Name: "equals", Length: 1, Fn: bEquals},
		{Name: "compare", Length: 5, Fn: bCompare},
		{Name: "indexOf", Length: 3, Fn: bIndexOf},
		{Name: "lastIndexOf", Length: 3, Fn: bLastIndexOf},
		{Name: "includes", Length: 3, Fn: bIncludes},
		{Name: "write", Length: 4, Fn: bWrite},
		{Name: "fill", Length: 4, Fn: bFill},
		{Name: "copy", Length: 4, Fn: bCopy},
		{Name: "swap16", Length: 0, Fn: bSwap16},
		{Name: "swap32", Length: 0, Fn: bSwap32},
		{Name: "swap64", Length: 0, Fn: bSwap64},
	})
	registerNumeric(v, proto)
}

func thisBuf(v *vm.VM, this vm.Value, method string) (*vm.BytesData, error) {
	if this.Kind == vm.KindObj {
		if bd, ok := v.AsBytes(this.Obj); ok {
			return bd, nil
		}
	}
	return nil, v.ThrowTypeError(fmt.Sprintf("Buffer.prototype.%s requires that 'this' be a Buffer.", method))
}

func requireBytesArg(v *vm.VM, val vm.Value, argName string) (*vm.BytesData, error) {
	// Validate that val is a Buffer or Uint8Array, throwing ERR_INVALID_ARG_TYPE otherwise.
	if val.Kind == vm.KindObj {
		if bd, ok := v.AsBytes(val.Obj); ok {
			return bd, nil
		}
	}
	return nil, nodeError(v, "TypeError", fmt.Sprintf("The %q argument must be an instance of Buffer or Uint8Array. Received %s", argName, received(v, val)), "ERR_INVALID_ARG_TYPE")
}

func bytesFrom(v *vm.VM, val vm.Value, second vm.Value) ([]byte, error) {
	// Convert a string, Buffer/Uint8Array, or array/array-like into freshly copied bytes.
	switch val.Kind {
	case vm.KindStr:
		enc, err := parseEncoding(v, second)
		if err != nil {
			return nil, err
		}
		return encodeText(v.Text(val.Str), enc), nil
	case vm.KindObj:
		if bd, ok := v.AsBytes(val.Obj); ok {
			src := bd.Slice()
			out := make([]byte, len(src))
			copy(out, src)
			return out, nil
		}
		if v.IsArray(val) {
			items := v.Obj(val.Obj).Items
			out := make([]byte, len(items))
			for i, el := range items {
				if el.IsUninit() {
					continue
				}
				n, err := v.ToNumber(el)
				if err != nil {
					return nil, err
				}
				out[i] = vm.ToU8(n)
			}
			return out, nil
		}
		lenVal, err := v.Get(val.Obj, v.Names.Length)
		if err != nil {
			return nil, err
		}
		if lenVal.Kind == vm.KindNum && lenVal.Num >= 0 && !math.IsNaN(lenVal.Num) {
			n := int(vm.ToInteger(lenVal.Num))
			out := make([]byte, n)
			for i := 0; i < n; i++ {
				el, err := v.Get(val.Obj, v.Atoms.Intern(fmt.Sprintf("%d", i)))
				if err != nil {
					return nil, err
				}
				num, err := v.ToNumber(el)
				if err != nil {
					return nil, err
				}
				out[i] = vm.ToU8(num)
			}
			return out, nil
		}
	}
	return nil, nodeError(v,
		"TypeError",
		fmt.Sprintf("The first argument must be of type string or an instance of Buffer, ArrayBuffer, or Array or an Array-like Object. Received %s", received(v, val)),
		"ERR_INVALID_ARG_TYPE",
	)
}

func bufferCall(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Support legacy Buffer(size) and Buffer(value, encoding) forms.
	first := vm.Arg(args, 0)
	if first.Kind == vm.KindNum {
		n, err := sizeArg(v, first)
		if err != nil {
			return vm.UndefVal(), err
		}
		return v.NewBytes(make([]byte, n), true), nil
	}
	data, err := bytesFrom(v, first, vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.NewBytes(data, true), nil
}

func bufferFrom(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	data, err := bytesFrom(v, vm.Arg(args, 0), vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.NewBytes(data, true), nil
}

func bufferOf(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Convert each argument with ToUint8 into a new Buffer.
	out := make([]byte, len(args))
	for i, a := range args {
		n, err := v.ToNumber(a)
		if err != nil {
			return vm.UndefVal(), err
		}
		out[i] = vm.ToU8(n)
	}
	return v.NewBytes(out, true), nil
}

func bufferCopyBytesFrom(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Copy a slice of a TypedArray/Buffer view with optional offset and length.
	view := vm.Arg(args, 0)
	if view.Kind != vm.KindObj {
		return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"view\" argument must be an instance of TypedArray. Received %s", received(v, view)), "ERR_INVALID_ARG_TYPE")
	}
	bd, ok := v.AsBytes(view.Obj)
	if !ok {
		return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"view\" argument must be an instance of TypedArray. Received %s", received(v, view)), "ERR_INVALID_ARG_TYPE")
	}

	src := bd.Slice()
	offset := 0
	if a := vm.Arg(args, 1); !a.IsUndef() {
		o, err := safeInteger(v, a, "offset")
		if err != nil {
			return vm.UndefVal(), err
		}
		offset = o
	}

	// Clamp length to remaining bytes and copy into a new Buffer.
	if offset >= len(src) {
		return v.NewBytes([]byte{}, true), nil
	}
	length := len(src) - offset
	if a := vm.Arg(args, 2); !a.IsUndef() {
		l, err := safeInteger(v, a, "length")
		if err != nil {
			return vm.UndefVal(), err
		}
		if l < length {
			length = l
		}
	}
	out := make([]byte, length)
	copy(out, src[offset:offset+length])
	return v.NewBytes(out, true), nil
}

func safeInteger(v *vm.VM, val vm.Value, name string) (int, error) {
	// Validate a non-negative integer argument with Node ERR_INVALID_ARG_TYPE / ERR_OUT_OF_RANGE.
	if val.Kind != vm.KindNum {
		return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"%s\" argument must be of type number. Received %s", name, received(v, val)), "ERR_INVALID_ARG_TYPE")
	}
	n := val.Num
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"%s\" is out of range. It must be an integer. Received %s", name, vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	if n < 0 || n > float64(vm.MaxArrayLen) {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"%s\" is out of range. It must be >= 0 and <= %d. Received %s", name, vm.MaxArrayLen, vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	return int(n), nil
}

func sizeArg(v *vm.VM, val vm.Value) (int, error) {
	// Validate a Buffer size argument in [0, MaxArrayLen].
	if val.Kind != vm.KindNum {
		return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"size\" argument must be of type number. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
	}
	n := val.Num
	if math.IsNaN(n) || n < 0 || n > float64(vm.MaxArrayLen) {
		return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"size\" is out of range. It must be >= 0 and <= %d. Received %s", vm.MaxArrayLen, vm.NumToString(n)), "ERR_OUT_OF_RANGE")
	}
	return int(math.Trunc(n)), nil
}

func fillSlice(v *vm.VM, data []byte, val vm.Value, enc encoding) error {
	// Repeat fill pattern (number, Buffer, or encoded string) across data.
	if len(data) == 0 {
		return nil
	}
	var pat []byte
	switch val.Kind {
	case vm.KindStr:
		pat = encodeText(v.Text(val.Str), enc)
	case vm.KindObj:
		if bd, ok := v.AsBytes(val.Obj); ok {
			// Clone source bytes so self-overlapping fills (e.g. buf.fill(buf.subarray(...))) are safe.
			pat = bytes.Clone(bd.Slice())
		} else {
			n, err := v.ToNumber(val)
			if err != nil {
				return err
			}
			pat = []byte{vm.ToU8(n)}
		}
	default:
		n, err := v.ToNumber(val)
		if err != nil {
			return err
		}
		pat = []byte{vm.ToU8(n)}
	}
	if len(pat) == 0 {
		clear(data)
		return nil
	}
	for filled := copy(data, pat); filled < len(data); filled *= 2 {
		copy(data[filled:], data[:filled])
	}
	return nil
}

func bufferAlloc(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Allocate a zero-filled Buffer of size, optionally filled with args[1] in encoding args[2].
	n, err := sizeArg(v, vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	data := make([]byte, n)
	fill := vm.Arg(args, 1)
	if !fill.IsUndef() {
		enc, err := parseEncoding(v, vm.Arg(args, 2))
		if err != nil {
			return vm.UndefVal(), err
		}
		if err := fillSlice(v, data, fill, enc); err != nil {
			return vm.UndefVal(), err
		}
	}
	return v.NewBytes(data, true), nil
}

func bufferAllocUnsafe(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	n, err := sizeArg(v, vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.NewBytes(make([]byte, n), true), nil
}

func bufferByteLength(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return byte length of a Buffer/Uint8Array or an encoded string.
	val := vm.Arg(args, 0)
	if val.Kind == vm.KindObj {
		if bd, ok := v.AsBytes(val.Obj); ok {
			return vm.NumVal(float64(bd.Length)), nil
		}
	}
	if val.Kind == vm.KindStr {
		enc, err := parseEncoding(v, vm.Arg(args, 1))
		if err != nil {
			return vm.UndefVal(), err
		}
		return vm.NumVal(float64(len(encodeText(v.Text(val.Str), enc)))), nil
	}
	return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"string\" argument must be of type string or an instance of Buffer or ArrayBuffer. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
}

func bufferConcat(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Concatenate an array of Buffers/Uint8Arrays up to optional totalLength.
	listVal := vm.Arg(args, 0)
	if listVal.Kind != vm.KindObj {
		return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"list\" argument must be an instance of Array. Received %s", received(v, listVal)), "ERR_INVALID_ARG_TYPE")
	}
	if !v.IsArray(listVal) {
		return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"list\" argument must be an instance of Array. Received %s", received(v, listVal)), "ERR_INVALID_ARG_TYPE")
	}
	items := v.Obj(listVal.Obj).Items
	slices := make([][]byte, 0, len(items))
	total := 0
	for i, el := range items {
		if el.Kind != vm.KindObj {
			return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"list[%d]\" argument must be an instance of Buffer or Uint8Array. Received %s", i, received(v, el)), "ERR_INVALID_ARG_TYPE")
		}
		bd, ok := v.AsBytes(el.Obj)
		if !ok {
			return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"list[%d]\" argument must be an instance of Buffer or Uint8Array. Received %s", i, received(v, el)), "ERR_INVALID_ARG_TYPE")
		}
		s := bd.Slice()
		slices = append(slices, s)
		total += len(s)
	}
	if tl := vm.Arg(args, 1); !tl.IsUndef() {
		t, err := safeInteger(v, tl, "totalLength")
		if err != nil {
			return vm.UndefVal(), err
		}
		total = t
	}
	out := make([]byte, total)
	pos := 0
	for _, s := range slices {
		if pos >= total {
			break
		}
		pos += copy(out[pos:], s)
	}
	return v.NewBytes(out, true), nil
}

func bufferIsBuffer(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	val := vm.Arg(args, 0)
	if val.Kind == vm.KindObj {
		if bd, ok := v.AsBytes(val.Obj); ok {
			return vm.BoolVal(bd.IsBuffer), nil
		}
	}
	return vm.BoolVal(false), nil
}

func bufferIsEncoding(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return true only for strings naming a supported Node encoding.
	val := vm.Arg(args, 0)
	if val.Kind != vm.KindStr {
		return vm.BoolVal(false), nil
	}
	_, ok := encodingOf(v.Text(val.Str))
	return vm.BoolVal(ok), nil
}

func bufferCompare(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Lexicographically compare two Buffers/Uint8Arrays, returning -1, 0, or 1.
	a, err := requireBytesArg(v, vm.Arg(args, 0), "buf1")
	if err != nil {
		return vm.UndefVal(), err
	}
	b, err := requireBytesArg(v, vm.Arg(args, 1), "buf2")
	if err != nil {
		return vm.UndefVal(), err
	}
	return vm.NumVal(float64(bytes.Compare(a.Slice(), b.Slice()))), nil
}

func clampSliceBound(v *vm.VM, arg vm.Value, length int, def int) (int, error) {
	// Convert an optional relative slice bound into [0, length].
	if arg.IsUndef() {
		return def, nil
	}
	num, err := v.ToNumber(arg)
	if err != nil {
		return 0, err
	}
	idx := vm.ToInteger(num)
	if math.IsInf(idx, -1) {
		return 0, nil
	}
	if math.IsInf(idx, 1) {
		return length, nil
	}

	i := int(idx)
	if i < 0 {
		i += length
		if i < 0 {
			return 0, nil
		}
	}
	if i > length {
		return length, nil
	}
	return i, nil
}

func bToString(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Decode bytes in [start, end) using the requested encoding (default UTF-8).
	bd, err := thisBuf(v, this, "toString")
	if err != nil {
		return vm.UndefVal(), err
	}
	enc, err := parseEncoding(v, vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}

	// Resolve start and end bounds against the Buffer's byte length.
	data := bd.Slice()
	start, err := clampSliceBound(v, vm.Arg(args, 1), len(data), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := clampSliceBound(v, vm.Arg(args, 2), len(data), len(data))
	if err != nil {
		return vm.UndefVal(), err
	}

	// Decode the clamped byte window.
	if end <= start {
		return v.StrVal(""), nil
	}
	return v.StrVal(decodeBytes(data[start:end], enc)), nil
}

func bToJSON(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return { type: "Buffer", data: [b0, b1, ...] }.
	bd, err := thisBuf(v, this, "toJSON")
	if err != nil {
		return vm.UndefVal(), err
	}
	data := bd.Slice()
	elems := make([]vm.Value, len(data))
	for i, b := range data {
		elems[i] = vm.NumVal(float64(b))
	}
	id := v.Plain(v.Realm.ObjectProto)
	v.Define(id, v.Atoms.Intern("type"), v.StrVal("Buffer"))
	v.Define(id, v.Atoms.Intern("data"), v.NewArray(elems))
	return vm.ObjVal(id), nil
}

func bSlice(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return a shared-memory Buffer view over [start, end).
	bd, err := thisBuf(v, this, "slice")
	if err != nil {
		return vm.UndefVal(), err
	}
	start, err := clampSliceBound(v, vm.Arg(args, 0), bd.Length, 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := clampSliceBound(v, vm.Arg(args, 1), bd.Length, bd.Length)
	if err != nil {
		return vm.UndefVal(), err
	}
	if end < start {
		end = start
	}
	return v.NewBytesView(bd.Store, bd.Offset+start, end-start, true), nil
}

func bEquals(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Check byte-for-byte equality with another Buffer or Uint8Array.
	bd, err := thisBuf(v, this, "equals")
	if err != nil {
		return vm.UndefVal(), err
	}
	other, err := requireBytesArg(v, vm.Arg(args, 0), "otherBuffer")
	if err != nil {
		return vm.UndefVal(), err
	}
	return vm.BoolVal(bytes.Equal(bd.Slice(), other.Slice())), nil
}

func bCompare(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Compare a slice of this Buffer against a slice of target Buffer.
	bd, err := thisBuf(v, this, "compare")
	if err != nil {
		return vm.UndefVal(), err
	}
	target, err := requireBytesArg(v, vm.Arg(args, 0), "target")
	if err != nil {
		return vm.UndefVal(), err
	}

	tData := target.Slice()
	sData := bd.Slice()
	tStart, err := clampSliceBound(v, vm.Arg(args, 1), len(tData), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	tEnd, err := clampSliceBound(v, vm.Arg(args, 2), len(tData), len(tData))
	if err != nil {
		return vm.UndefVal(), err
	}
	sStart, err := clampSliceBound(v, vm.Arg(args, 3), len(sData), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	sEnd, err := clampSliceBound(v, vm.Arg(args, 4), len(sData), len(sData))
	if err != nil {
		return vm.UndefVal(), err
	}
	if tEnd < tStart {
		tEnd = tStart
	}
	if sEnd < sStart {
		sEnd = sStart
	}
	return vm.NumVal(float64(bytes.Compare(sData[sStart:sEnd], tData[tStart:tEnd]))), nil
}

func needleOf(v *vm.VM, val vm.Value, enc encoding) ([]byte, error) {
	// Convert a search target (string, Buffer/Uint8Array, or byte number) to bytes.
	switch val.Kind {
	case vm.KindStr:
		return encodeText(v.Text(val.Str), enc), nil
	case vm.KindNum:
		return []byte{vm.ToU8(val.Num)}, nil
	case vm.KindObj:
		if bd, ok := v.AsBytes(val.Obj); ok {
			return bd.Slice(), nil
		}
	}
	return nil, nodeError(v, "TypeError", fmt.Sprintf("The \"value\" argument must be of type number or an instance of Buffer or Uint8Array. Received %s", received(v, val)), "ERR_INVALID_ARG_TYPE")
}

func indexSearch(v *vm.VM, this vm.Value, args []vm.Value, name string, last bool) (int, error) {
	// Parse value, optional byteOffset, and optional encoding, then search forward or backward.
	bd, err := thisBuf(v, this, name)
	if err != nil {
		return -1, err
	}
	data := bd.Slice()
	val := vm.Arg(args, 0)
	offsetArg := vm.Arg(args, 1)
	encArg := vm.Arg(args, 2)
	if offsetArg.Kind == vm.KindStr {
		encArg = offsetArg
		offsetArg = vm.UndefVal()
	}
	enc, err := parseEncoding(v, encArg)
	if err != nil {
		return -1, err
	}
	needle, err := needleOf(v, val, enc)
	if err != nil {
		return -1, err
	}

	if !last {
		off, err := clampSliceBound(v, offsetArg, len(data), 0)
		if err != nil {
			return -1, err
		}
		if len(needle) == 0 {
			return off, nil
		}
		if off > len(data)-len(needle) {
			return -1, nil
		}
		idx := bytes.Index(data[off:], needle)
		if idx < 0 {
			return -1, nil
		}
		return off + idx, nil
	}

	// Node treats a NaN byteOffset as "search the whole buffer" and, for a
	// non-empty needle, a negative offset before the start as "no match".
	off := len(data)
	if !offsetArg.IsUndef() {
		num, err := v.ToNumber(offsetArg)
		if err != nil {
			return -1, err
		}
		if !math.IsNaN(num) {
			idx := vm.ToInteger(num)
			if idx < 0 && idx+float64(len(data)) < 0 && len(needle) > 0 {
				return -1, nil
			}
			o, err := clampSliceBound(v, vm.NumVal(idx), len(data), len(data))
			if err != nil {
				return -1, err
			}
			off = o
		}
	}
	if len(needle) == 0 {
		if off > len(data) {
			return len(data), nil
		}
		return off, nil
	}
	maxStart := off
	if maxStart > len(data)-len(needle) {
		maxStart = len(data) - len(needle)
	}
	if maxStart < 0 {
		return -1, nil
	}
	return bytes.LastIndex(data[:maxStart+len(needle)], needle), nil
}

func bIndexOf(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	idx, err := indexSearch(v, this, args, "indexOf", false)
	if err != nil {
		return vm.UndefVal(), err
	}
	return vm.NumVal(float64(idx)), nil
}

func bLastIndexOf(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	idx, err := indexSearch(v, this, args, "lastIndexOf", true)
	if err != nil {
		return vm.UndefVal(), err
	}
	return vm.NumVal(float64(idx)), nil
}

func bIncludes(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	idx, err := indexSearch(v, this, args, "includes", false)
	if err != nil {
		return vm.UndefVal(), err
	}
	return vm.BoolVal(idx >= 0), nil
}

func bWrite(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Write encoded string into this Buffer at optional offset/length, returning bytes written.
	bd, err := thisBuf(v, this, "write")
	if err != nil {
		return vm.UndefVal(), err
	}
	strVal := vm.Arg(args, 0)
	if strVal.Kind != vm.KindStr {
		return vm.UndefVal(), nodeError(v, "TypeError", fmt.Sprintf("The \"string\" argument must be of type string. Received %s", received(v, strVal)), "ERR_INVALID_ARG_TYPE")
	}
	data := bd.Slice()
	offArg, lenArg, encArg := vm.Arg(args, 1), vm.Arg(args, 2), vm.Arg(args, 3)
	if offArg.Kind == vm.KindStr {
		encArg = offArg
		offArg = vm.UndefVal()
		lenArg = vm.UndefVal()
	} else if lenArg.Kind == vm.KindStr {
		encArg = lenArg
		lenArg = vm.UndefVal()
	}

	enc, err := parseEncoding(v, encArg)
	if err != nil {
		return vm.UndefVal(), err
	}
	offset := 0
	if !offArg.IsUndef() {
		o, err := safeInteger(v, offArg, "offset")
		if err != nil {
			return vm.UndefVal(), err
		}
		if o > len(data) {
			return vm.UndefVal(), nodeError(v, "RangeError", fmt.Sprintf("The value of \"offset\" is out of range. It must be >= 0 and <= %d. Received %d", len(data), o), "ERR_OUT_OF_RANGE")
		}
		offset = o
	}
	maxLen := len(data) - offset
	if !lenArg.IsUndef() {
		l, err := safeInteger(v, lenArg, "length")
		if err != nil {
			return vm.UndefVal(), err
		}
		if l < maxLen {
			maxLen = l
		}
	}

	encoded := encodeText(v.Text(strVal.Str), enc)
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
		if enc == encUTF8 {
			for len(encoded) > 0 && !utf8.Valid(encoded) {
				encoded = encoded[:len(encoded)-1]
			}
		} else if enc == encUTF16LE && len(encoded)%2 != 0 {
			encoded = encoded[:len(encoded)-1]
		}
	}
	n := copy(data[offset:offset+maxLen], encoded)
	return vm.NumVal(float64(n)), nil
}

func bFill(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Fill [offset, end) in place with val (under optional encoding) and return this.
	bd, err := thisBuf(v, this, "fill")
	if err != nil {
		return vm.UndefVal(), err
	}
	data := bd.Slice()
	val := vm.Arg(args, 0)
	offArg, endArg, encArg := vm.Arg(args, 1), vm.Arg(args, 2), vm.Arg(args, 3)
	if offArg.Kind == vm.KindStr {
		encArg = offArg
		offArg = vm.UndefVal()
		endArg = vm.UndefVal()
	} else if endArg.Kind == vm.KindStr {
		encArg = endArg
		endArg = vm.UndefVal()
	}

	enc, err := parseEncoding(v, encArg)
	if err != nil {
		return vm.UndefVal(), err
	}
	start, err := clampSliceBound(v, offArg, len(data), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := clampSliceBound(v, endArg, len(data), len(data))
	if err != nil {
		return vm.UndefVal(), err
	}
	if end > start {
		if err := fillSlice(v, data[start:end], val, enc); err != nil {
			return vm.UndefVal(), err
		}
	}
	return this, nil
}

func bCopy(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Copy bytes from this[sourceStart:sourceEnd] into target[targetStart:], returning bytes copied.
	bd, err := thisBuf(v, this, "copy")
	if err != nil {
		return vm.UndefVal(), err
	}
	target, err := requireBytesArg(v, vm.Arg(args, 0), "target")
	if err != nil {
		return vm.UndefVal(), err
	}

	sData := bd.Slice()
	tData := target.Slice()
	tStart, err := clampSliceBound(v, vm.Arg(args, 1), len(tData), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	sStart, err := clampSliceBound(v, vm.Arg(args, 2), len(sData), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	sEnd, err := clampSliceBound(v, vm.Arg(args, 3), len(sData), len(sData))
	if err != nil {
		return vm.UndefVal(), err
	}
	if sEnd <= sStart || tStart >= len(tData) {
		return vm.NumVal(0), nil
	}
	n := copy(tData[tStart:], sData[sStart:sEnd])
	return vm.NumVal(float64(n)), nil
}

func swapBytes(v *vm.VM, this vm.Value, width int) (vm.Value, error) {
	// Reverse byte order in-place for each fixed-width element; require divisible length.
	name := fmt.Sprintf("swap%d", width*8)
	bd, err := thisBuf(v, this, name)
	if err != nil {
		return vm.UndefVal(), err
	}
	data := bd.Slice()
	if len(data)%width != 0 {
		return vm.UndefVal(), nodeError(v, "RangeError", fmt.Sprintf("Buffer size must be a multiple of %d-bits", width*8), "ERR_INVALID_BUFFER_SIZE")
	}
	for i := 0; i < len(data); i += width {
		for l, r := i, i+width-1; l < r; l, r = l+1, r-1 {
			data[l], data[r] = data[r], data[l]
		}
	}
	return this, nil
}

func bSwap16(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return swapBytes(v, this, 2)
}

func bSwap32(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return swapBytes(v, this, 4)
}

func bSwap64(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return swapBytes(v, this, 8)
}
