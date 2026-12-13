// Package buffer implements Node's Buffer: a Uint8Array whose text
// conversions default to UTF-8, with Node's encodings, errors and codes. It
// follows psychoscript's builtins/buffer.rs: each function below names the
// psychoscript function it ports when the name differs.
package buffer

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/vm"
)

// encoding is one of the text encodings Buffer accepts.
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

// maxCopyArg is the largest copy offset psychoscript's b_copy accepts,
// usize::MAX >> 12 on a 64-bit host.
const maxCopyArg = math.MaxUint64 >> 12

// encodingOf returns the encoding name names, matched without regard to
// ASCII case.
func encodingOf(name string) (encoding, bool) {
	switch asciiLower(name) {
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
	}
	return encUTF8, false
}

// asciiLower lowers the ASCII letters of s and leaves every other byte.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// nodeError throws the error of kind with Node's code property.
func nodeError(v *vm.VM, kind, msg, code string) error {
	// Pick the prototype of the error kind, then add the code.
	proto := v.Realm.ErrorProto
	switch kind {
	case "RangeError":
		proto = v.Realm.RangeErrorProto
	case "TypeError":
		proto = v.Realm.TypeErrorProto
	}
	e := v.MakeError(proto, msg)
	v.Define(e.Obj, v.Atoms.Intern("code"), v.StrVal(code))
	return v.Throw(e)
}

// received is how Node's argument errors show the value they received.
func received(v *vm.VM, val vm.Value) string {
	switch val.Kind {
	case vm.KindUndef, vm.KindUninit:
		return "undefined"
	case vm.KindNull:
		return "null"
	case vm.KindStr:
		// The host cuts a value past 28 code units to its first 25.
		units := vm.UnitsOf(v.Text(val.Str))
		if len(units) > 28 {
			return "type string ('" + vm.StringFromUnits(units[:25]) + "...')"
		}
		return "type string ('" + v.Text(val.Str) + "')"
	case vm.KindNum:
		return "type number (" + vm.NumToString(val.Num) + ")"
	case vm.KindBool:
		return "type boolean (" + strconv.FormatBool(val.Bool) + ")"
	case vm.KindBig:
		return "type bigint (" + v.BigOf(val).Int().Text(10) + "n)"
	case vm.KindSym:
		return "type symbol (" + v.SymbolText(val) + ")"
	case vm.KindObj:
		if v.IsCallable(val) {
			return "function "
		}
		name := ""
		if c := v.GetObj(val.Obj, v.Names.Constructor); c.Kind == vm.KindObj {
			if n := v.GetObj(c.Obj, v.Names.Name); n.Kind == vm.KindStr {
				name = v.Text(n.Str)
			}
		}
		if name == "" {
			return "[Object: null prototype]"
		}
		return "an instance of " + name
	}
	return "an instance of Object"
}

// parseEncoding reads an encoding argument: undefined gives ok false, a
// known name its encoding, and anything else throws ERR_UNKNOWN_ENCODING.
func parseEncoding(v *vm.VM, val vm.Value) (encoding, bool, error) {
	var text string
	switch val.Kind {
	case vm.KindUndef:
		return encUTF8, false, nil
	case vm.KindStr:
		text = v.Text(val.Str)
		if enc, ok := encodingOf(text); ok {
			return enc, true, nil
		}
	default:
		s, err := v.ToString(val)
		if err != nil {
			return encUTF8, false, err
		}
		text = s
	}
	return encUTF8, false, nodeError(v, "TypeError", "Unknown encoding: "+text, "ERR_UNKNOWN_ENCODING")
}

// encodingOr is parseEncoding with UTF-8 for undefined.
func encodingOr(v *vm.VM, val vm.Value) (encoding, error) {
	enc, _, err := parseEncoding(v, val)
	return enc, err
}

// encode returns the bytes of VM text s in enc: UTF-8 writes a lone
// surrogate as U+FFFD, the single-byte and UTF-16 encodings take its code
// units.
func encode(s string, enc encoding) []byte {
	switch enc {
	case encUTF8:
		return []byte(vm.HostText(s))
	case encHex:
		out := make([]byte, 0, len(s)/2)
		for i := 0; i+1 < len(s); i += 2 {
			hi, ok1 := hexVal(s[i])
			lo, ok2 := hexVal(s[i+1])
			if !ok1 || !ok2 {
				break
			}
			out = append(out, hi<<4|lo)
		}
		return out
	case encBase64, encBase64URL:
		return vm.Base64DecodeNode(s)
	case encLatin1, encASCII:
		units := vm.UnitsOf(s)
		out := make([]byte, len(units))
		for i, u := range units {
			out[i] = byte(u)
		}
		return out
	default:
		units := vm.UnitsOf(s)
		out := make([]byte, len(units)*2)
		for i, u := range units {
			binary.LittleEndian.PutUint16(out[i*2:], u)
		}
		return out
	}
}

// hexVal is the value of hex digit c.
func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// byteLength is the length encode(s, enc) gives, without encoding.
func byteLength(s string, enc encoding) int {
	switch enc {
	case encUTF8:
		return len(vm.HostText(s))
	case encLatin1, encASCII:
		return vm.UnitLen(s)
	case encUTF16LE:
		return vm.UnitLen(s) * 2
	case encHex:
		return len(s) / 2
	default:
		n := len(s)
		for range 2 {
			if n > 0 && s[n-1] == '=' {
				n--
			}
		}
		return n * 3 / 4
	}
}

// decode returns the VM text of data in enc.
func decode(data []byte, enc encoding) string {
	switch enc {
	case encUTF8:
		return externalText(lossyUTF8(data))
	case encHex:
		return vm.HexEncode(data)
	case encBase64:
		return vm.Base64Encode(data, false, true)
	case encBase64URL:
		return vm.Base64Encode(data, true, false)
	case encLatin1:
		var b strings.Builder
		for _, c := range data {
			b.WriteRune(rune(c))
		}
		return externalText(b.String())
	case encASCII:
		out := make([]byte, len(data))
		for i, c := range data {
			out[i] = c & 0x7f
		}
		return string(out)
	default:
		// An odd last byte is dropped; lone surrogates stay.
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		return vm.StringFromUnits(units)
	}
}

// externalText is host text as VM text: a literal U+10FFFF is doubled.
func externalText(s string) string {
	if !vm.HasMark(s) {
		return s
	}
	return strings.ReplaceAll(s, string(vm.LoneSurrogateMark), string(vm.LoneSurrogateMark)+string(vm.LoneSurrogateMark))
}

// lossyUTF8 decodes data, replacing each maximal invalid subpart with
// U+FFFD, as Rust's String::from_utf8_lossy does.
func lossyUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r != utf8.RuneError || size > 1 {
			b.Write(data[i : i+size])
			i += size
			continue
		}
		b.WriteRune(utf8.RuneError)
		i += invalidSubpartLen(data[i:])
	}
	return b.String()
}

// invalidSubpartLen is the length of the maximal subpart of the invalid
// sequence at the start of s: its lead byte and the continuation bytes that
// could still begin a valid sequence.
func invalidSubpartLen(s []byte) int {
	// The lead byte fixes how many continuation bytes may follow and the range of the first.
	lo, hi := byte(0x80), byte(0xBF)
	need := 0
	switch c := s[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	case c == 0xF4:
		need, hi = 3, 0x8F
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(s) && s[n] >= lo && s[n] <= hi {
		n++
		lo, hi = 0x80, 0xBF
	}
	return n
}

// Setup installs the Buffer constructor, its statics and Buffer.prototype.
func Setup(v *vm.VM) {
	// Buffer.prototype inherits Uint8Array.prototype, and Buffer inherits
	// Uint8Array's statics (fromHex, fromBase64, BYTES_PER_ELEMENT).
	up := v.Realm.BytesProtos[vm.BytesElemUint8]
	proto := v.Plain(up)
	v.Realm.BufferProto = proto
	ctor := v.Ctor("Buffer", 2, bufferCall, proto, vm.UndefVal())
	if u8 := v.GetObj(up, v.Names.Constructor); u8.Kind == vm.KindObj {
		v.Obj(ctor.Obj).Proto = u8.Obj
	}
	v.Methods(ctor.Obj, []vm.MethodSpec{
		{Name: "of", Length: 0, Fn: bufferOf},
		{Name: "copyBytesFrom", Length: 3, Fn: bufferCopyBytesFrom},
		{Name: "from", Length: 3, Fn: bufferCall},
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

	// The prototype methods, then the numeric accessors, then the swaps.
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
	})
	registerNumeric(v, proto)
	v.Methods(proto, []vm.MethodSpec{
		{Name: "swap16", Length: 0, Fn: bSwap16},
		{Name: "swap32", Length: 0, Fn: bSwap32},
		{Name: "swap64", Length: 0, Fn: bSwap64},
	})
}

// wrap allocates a Buffer owning data.
func wrap(v *vm.VM, data []byte) vm.Value {
	return jsbytes.NewBytes(v, data, true)
}

// thisBuf is the receiver of a Buffer.prototype method: any typed array,
// ArrayBuffer or DataView.
func thisBuf(v *vm.VM, this vm.Value, name string) (jsbytes.Bytes, error) {
	if b, ok := jsbytes.AsBytes(v, this); ok {
		return b, nil
	}
	return jsbytes.Bytes{}, v.ThrowIncompatible("Buffer.prototype."+name, this)
}

// bytesOf copies the bytes of a Uint8Array or Buffer.
func bytesOf(v *vm.VM, val vm.Value) ([]byte, bool) {
	b, ok := asU8(v, val)
	if !ok {
		return nil, false
	}
	return b.ToVec(v), true
}

// asU8 is the view of a Uint8Array or Buffer.
func asU8(v *vm.VM, val vm.Value) (jsbytes.Bytes, bool) {
	b, ok := jsbytes.AsBytes(v, val)
	if !ok || b.Elem != jsbytes.ElemU8 {
		return jsbytes.Bytes{}, false
	}
	return b, true
}

// arrayItems returns array id's elements, a hole read through the
// prototype chain, after checking the length against the array limit.
func arrayItems(v *vm.VM, id vm.Id) ([]vm.Value, error) {
	// Refuse an array past the limit, then read each element.
	items := v.Obj(id).Items
	if len(items) > vm.MaxArrayItems {
		return nil, v.ThrowRangeError("Invalid array length")
	}
	out := make([]vm.Value, len(items))
	for i, it := range items {
		if it.Kind == vm.KindUninit {
			x, err := v.Get(id, v.Atoms.Intern(strconv.Itoa(i)))
			if err != nil {
				return nil, err
			}
			it = x
		}
		out[i] = it
	}
	return out, nil
}

// u8sOf converts each value with ToNumber and then ToUint8.
func u8sOf(v *vm.VM, vals []vm.Value) ([]byte, error) {
	out := make([]byte, len(vals))
	for i, x := range vals {
		n, err := v.ToNumber(x)
		if err != nil {
			return nil, err
		}
		out[i] = vm.ToU8(n)
	}
	return out, nil
}

// bytesFrom is the bytes Buffer.from takes from value: a string's in the
// encoding second names, a Uint8Array's copied whole, an array's elements,
// a {type: "Buffer", data} object's data, or an array-like's elements.
func bytesFrom(v *vm.VM, val, second vm.Value) ([]byte, error) {
	if val.Kind == vm.KindStr {
		enc, err := encodingOr(v, second)
		if err != nil {
			return nil, err
		}
		s := v.Text(val.Str)
		if byteLength(s, enc) > vm.MaxArrayItems {
			return nil, v.ThrowRangeError("Invalid array length")
		}
		return encode(s, enc), nil
	}

	// As in Node, the offset and length apply only to an ArrayBuffer, so
	// bytes are copied whole.
	if data, ok := bytesOf(v, val); ok {
		return data, nil
	}
	if val.Kind == vm.KindObj {
		id := val.Obj
		if v.Obj(id).Kind == vm.ObjArray {
			items, err := arrayItems(v, id)
			if err != nil {
				return nil, err
			}
			return u8sOf(v, items)
		}
		t := v.GetObj(id, v.Atoms.Intern("type"))
		d := v.GetObj(id, v.Atoms.Intern("data"))
		if t.Kind == vm.KindStr && v.Text(t.Str) == "Buffer" && d.Kind == vm.KindObj && v.Obj(d.Obj).Kind == vm.ObjArray {
			items, err := arrayItems(v, d.Obj)
			if err != nil {
				return nil, err
			}
			return u8sOf(v, items)
		}
		if l := v.GetObj(id, v.Names.Length); l.Kind == vm.KindNum {
			n := math.Max(vm.ToInteger(l.Num), 0)
			if n > vm.MaxArrayItems {
				return nil, v.ThrowRangeError("Invalid array length")
			}
			out := make([]byte, int(n))
			for i := range out {
				x, err := v.Get(id, v.Atoms.Intern(strconv.Itoa(i)))
				if err != nil {
					return nil, err
				}
				num, err := v.ToNumber(x)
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
		"The first argument must be of type string or an instance of Buffer, Uint8Array, or Array or an Array-like Object. Received "+v.DescribeValue(val),
		"ERR_INVALID_ARG_TYPE",
	)
}

// bufferCall is Buffer, called or constructed, and Buffer.from.
func bufferCall(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	data, err := bytesFrom(v, vm.Arg(args, 0), vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	return wrap(v, data), nil
}

// bufferOf is Buffer.of: each argument's number, without calling program
// code, as a byte.
func bufferOf(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	data := make([]byte, len(args))
	for i, a := range args {
		n, err := builtinNumber(v, a)
		if err != nil {
			return vm.UndefVal(), err
		}
		data[i] = vm.ToU8(n)
	}
	return wrap(v, data), nil
}

// bufferCopyBytesFrom is Node's copyBytesFrom: the bytes of a typed array's
// elements from offset, length of them.
func bufferCopyBytesFrom(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// The view must be a typed array; an empty one gives an empty Buffer.
	view := vm.Arg(args, 0)
	b, ok := jsbytes.AsTyped(v, view)
	if !ok {
		msg := "The \"view\" argument must be an instance of TypedArray. Received " + v.DescribeValue(view)
		return vm.UndefVal(), nodeError(v, "TypeError", msg, "ERR_INVALID_ARG_TYPE")
	}
	if b.Len == 0 {
		return wrap(v, nil), nil
	}

	// The offset and length, each when given, narrow the elements.
	offset, length := vm.Arg(args, 1), vm.Arg(args, 2)
	start, end := 0, b.Len
	if !offset.IsUndef() {
		n, err := safeInteger(v, offset, "offset")
		if err != nil {
			return vm.UndefVal(), err
		}
		if n >= float64(b.Len) {
			return wrap(v, nil), nil
		}
		start = int(n)
	}
	if !length.IsUndef() {
		n, err := safeInteger(v, length, "length")
		if err != nil {
			return vm.UndefVal(), err
		}
		end = int(math.Min(float64(start)+n, float64(b.Len)))
	}
	size := b.Elem.Size()
	if (end-start)*size > vm.MaxArrayItems {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}
	data := bytes.Clone(b.Data(v)[start*size : end*size])
	return wrap(v, data), nil
}

// safeInteger is Node's validateInteger from 0 to Number.MAX_SAFE_INTEGER,
// of an argument read as its number without calling program code when it
// is an object other than a typed array.
func safeInteger(v *vm.VM, val vm.Value, name string) (float64, error) {
	// An object other than a typed array is read as its number.
	if val.Kind == vm.KindObj {
		if _, ok := jsbytes.AsTyped(v, val); !ok {
			n, err := builtinNumber(v, val)
			if err != nil {
				return 0, err
			}
			val = vm.NumVal(n)
		}
	}
	if val.Kind != vm.KindNum {
		return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"%s\" argument must be of type number. Received %s", name, received(v, val)), "ERR_INVALID_ARG_TYPE")
	}
	n := val.Num
	var rng string
	switch {
	case math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n:
		rng = "an integer"
	case n < 0 || n > 9007199254740991:
		rng = ">= 0 && <= 9007199254740991"
	default:
		return n, nil
	}

	// Node groups the digits of an integer past 2^32 in threes, from the
	// right of its text.
	shown := vm.NumToString(n)
	if math.Trunc(n) == n && math.Abs(n) > 4294967296 {
		shown = groupDigits(shown)
	}
	return 0, nodeError(v, "RangeError", fmt.Sprintf("The value of \"%s\" is out of range. It must be %s. Received %s", name, rng, shown), "ERR_OUT_OF_RANGE")
}

// groupDigits separates the digits of integer text s in threes from the
// right with underscores, after any sign.
func groupDigits(s string) string {
	// Split off the sign, then group the digits.
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	var b strings.Builder
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('_')
		}
		b.WriteByte(s[i])
	}
	return sign + b.String()
}

// size reads a Buffer size: an integer from 0 to the array limit.
func size(v *vm.VM, val vm.Value) (int, error) {
	n, err := v.ToNumber(val)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > vm.MaxArrayItems {
		s, err := v.ToString(val)
		if err != nil {
			return 0, err
		}
		return 0, nodeError(v, "RangeError", "The argument 'size' is invalid. Received "+s, "ERR_OUT_OF_RANGE")
	}
	return int(n), nil
}

// fillWith fills data with a fill value as Node's fill reads it: a string
// in enc, a number or boolean as one byte, a Uint8Array's bytes, or any
// other value's number. An empty pattern leaves data as it is.
func fillWith(v *vm.VM, data []byte, val vm.Value, enc encoding) error {
	// Build the pattern from the fill value.
	var pat []byte
	switch val.Kind {
	case vm.KindStr:
		pat = encode(v.Text(val.Str), enc)
		if len(pat) == 0 && len(data) != 0 {
			pat = []byte{0}
		}
	case vm.KindNum:
		pat = []byte{vm.ToU8(val.Num)}
	case vm.KindBool:
		pat = []byte{0}
		if val.Bool {
			pat[0] = 1
		}
	default:
		if b, ok := bytesOf(v, val); ok {
			pat = b
		} else {
			n, err := v.ToNumber(val)
			if err != nil {
				return err
			}
			pat = []byte{vm.ToU8(n)}
		}
	}
	if len(pat) == 0 {
		return nil
	}
	for i := range data {
		data[i] = pat[i%len(pat)]
	}
	return nil
}

// bufferAlloc is Buffer.alloc: size zeroed bytes, filled when a fill value
// is given; the encoding is read only for a string fill.
func bufferAlloc(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the size and allocate zeroed bytes.
	n, err := size(v, vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	data := make([]byte, n)
	if fill := vm.Arg(args, 1); !fill.IsUndef() {
		enc := encUTF8
		if fill.Kind == vm.KindStr {
			if enc, err = encodingOr(v, vm.Arg(args, 2)); err != nil {
				return vm.UndefVal(), err
			}
		}
		if err := fillWith(v, data, fill, enc); err != nil {
			return vm.UndefVal(), err
		}
	}
	return wrap(v, data), nil
}

// bufferAllocUnsafe is Buffer.allocUnsafe and allocUnsafeSlow, zeroed.
func bufferAllocUnsafe(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	n, err := size(v, vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	return wrap(v, make([]byte, n)), nil
}

// bufferByteLength is Buffer.byteLength: a Uint8Array's length, or the
// length of any other value's string in the encoding. Node and Bun count
// an unknown or empty encoding as UTF-8 here.
func bufferByteLength(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// A Uint8Array is measured by its length.
	val := vm.Arg(args, 0)
	if b, ok := asU8(v, val); ok {
		return vm.NumVal(float64(b.Len)), nil
	}
	s, err := v.ToString(val)
	if err != nil {
		return vm.UndefVal(), err
	}
	enc := encUTF8
	if e := vm.Arg(args, 1); e.Kind == vm.KindStr {
		enc, _ = encodingOf(v.Text(e.Str))
	}
	return vm.NumVal(float64(byteLength(s, enc))), nil
}

// bufferConcat is Buffer.concat: the bytes of an array of Uint8Arrays, cut
// or zero padded to the total length when one is given.
func bufferConcat(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// The list must be an array.
	list := vm.Arg(args, 0)
	if list.Kind != vm.KindObj || v.Obj(list.Obj).Kind != vm.ObjArray {
		return vm.UndefVal(), v.ThrowTypeError("Buffer.concat expects an array of Buffers, received " + v.DescribeValue(list) + ".")
	}
	items, err := arrayItems(v, list.Obj)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Only the views here: copying each part before the total is checked
	// would let one buffer listed many times fill the host's memory.
	parts := make([]jsbytes.Bytes, len(items))
	for i, it := range items {
		b, ok := asU8(v, it)
		if !ok {
			return vm.UndefVal(), v.ThrowTypeError("Buffer.concat expects an array of Buffers, received " + v.DescribeValue(it) + " in it.")
		}
		parts[i] = b
	}
	total := 0
	if t := vm.Arg(args, 1); t.IsUndef() {
		for _, p := range parts {
			total += p.ByteLen()
		}
	} else if total, err = size(v, t); err != nil {
		return vm.UndefVal(), err
	}
	if total > vm.MaxArrayItems {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}
	out := make([]byte, 0, total)
	for _, p := range parts {
		data := p.Data(v)
		out = append(out, data[:min(len(data), total-len(out))]...)
		if len(out) == total {
			break
		}
	}
	return wrap(v, out[:total]), nil
}

// bufferIsBuffer is Buffer.isBuffer.
func bufferIsBuffer(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	b, ok := asU8(v, vm.Arg(args, 0))
	return vm.BoolVal(ok && b.Buffer), nil
}

// bufferIsEncoding is Buffer.isEncoding.
func bufferIsEncoding(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	val := vm.Arg(args, 0)
	if val.Kind != vm.KindStr {
		return vm.BoolVal(false), nil
	}
	_, ok := encodingOf(v.Text(val.Str))
	return vm.BoolVal(ok), nil
}

// bufferCompare is Buffer.compare.
func bufferCompare(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	a, ok1 := bytesOf(v, vm.Arg(args, 0))
	b, ok2 := bytesOf(v, vm.Arg(args, 1))
	if !ok1 || !ok2 {
		return vm.UndefVal(), v.ThrowTypeError("Buffer.compare expects two Buffers or Uint8Arrays.")
	}
	return vm.NumVal(float64(bytes.Compare(a, b))), nil
}

// bToString is Buffer.prototype.toString: the text of the bytes from start
// to end in the encoding.
func bToString(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Copy the bytes, then read the encoding before the range.
	b, err := thisBuf(v, this, "toString")
	if err != nil {
		return vm.UndefVal(), err
	}
	data := b.ToVec(v)
	enc, err := encodingOr(v, vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}

	// A NaN start is 0 and a NaN end the length, as Rust's max and min
	// take the number.
	n := float64(len(data))
	start, end := 0.0, n
	if a := vm.Arg(args, 1); !a.IsUndef() {
		x, err := v.ToNumber(a)
		if err != nil {
			return vm.UndefVal(), err
		}
		start = maxNum(x, 0)
	}
	if a := vm.Arg(args, 2); !a.IsUndef() {
		x, err := v.ToNumber(a)
		if err != nil {
			return vm.UndefVal(), err
		}
		end = minNum(x, n)
	}
	s, e := vm.ToInteger(start), math.Max(vm.ToInteger(end), 0)
	if s < e && s < n {
		data = data[int(s):int(e)]
	} else {
		data = nil
	}
	return v.StrVal(decode(data, enc)), nil
}

// maxNum is Rust's f64::max: a NaN operand gives the other.
func maxNum(a, b float64) float64 {
	if math.IsNaN(a) || a < b {
		return b
	}
	return a
}

// minNum is Rust's f64::min: a NaN operand gives the other.
func minNum(a, b float64) float64 {
	if math.IsNaN(a) || a > b {
		return b
	}
	return a
}

// bToJSON is Buffer.prototype.toJSON: {type: "Buffer", data: [bytes]}.
func bToJSON(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "toJSON")
	if err != nil {
		return vm.UndefVal(), err
	}

	// The data is an array of the byte values.
	data := b.ToVec(v)
	elems := make([]vm.Value, len(data))
	for i, c := range data {
		elems[i] = vm.NumVal(float64(c))
	}
	arr := v.NewArray(elems)

	// Wrap it with the type tag.
	id := v.Plain(v.Realm.ObjectProto)
	v.Define(id, v.Atoms.Intern("type"), v.StaticStr("Buffer"))
	v.Define(id, v.Atoms.Intern("data"), arr)
	return vm.ObjVal(id), nil
}

// bSlice is Buffer.prototype.slice and subarray: a Buffer view of the
// receiver's elements from start to end.
func bSlice(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "slice")
	if err != nil {
		return vm.UndefVal(), err
	}

	// clamp resolves a start or end: undefined is the fallback, NaN is 0
	// and a negative index counts from the end.
	n := float64(b.Len)
	clamp := func(a vm.Value, fallback float64) (int, error) {
		// Undefined takes the fallback.
		if a.IsUndef() {
			return int(fallback), nil
		}

		// NaN is 0; any other number is truncated.
		x, err := v.ToNumber(a)
		if err != nil {
			return 0, err
		}
		i := 0.0
		if !math.IsNaN(x) {
			i = math.Trunc(x)
		}
		if i < 0 {
			return int(math.Max(n+i, 0)), nil
		}
		return int(math.Min(i, n)), nil
	}

	// Resolve the bounds; an end before the start gives an empty view.
	s, err := clamp(vm.Arg(args, 0), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	e, err := clamp(vm.Arg(args, 1), n)
	if err != nil {
		return vm.UndefVal(), err
	}
	e = min(max(e, s), b.Len)
	s = min(s, e)
	view := jsbytes.Bytes{Store: b.Store, Start: b.Start + s*b.Elem.Size(), Len: e - s, Buffer: true, Elem: b.Elem}
	return jsbytes.ViewValue(v, view), nil
}

// bEquals is Buffer.prototype.equals.
func bEquals(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "equals")
	if err != nil {
		return vm.UndefVal(), err
	}
	other := vm.Arg(args, 0)
	o, ok := bytesOf(v, other)
	if !ok {
		return vm.UndefVal(), v.ThrowTypeError("The \"otherBuffer\" argument must be an instance of Buffer or Uint8Array. Received " + v.DescribeValue(other))
	}
	return vm.BoolVal(bytes.Equal(b.Data(v), o)), nil
}

// rangeArg reads an optional integer argument from 0 to maxVal.
func rangeArg(v *vm.VM, val vm.Value, name string, def int, maxVal uint64) (int, error) {
	switch val.Kind {
	case vm.KindUndef:
		return def, nil
	case vm.KindNum:
		n := val.Num
		if !(n >= 0 && n <= float64(maxVal) && math.Trunc(n) == n) {
			msg := fmt.Sprintf("The value of \"%s\" is out of range. It must be >= 0 and <= %d. Received %s", name, maxVal, vm.NumToString(n))
			return 0, nodeError(v, "RangeError", msg, "ERR_OUT_OF_RANGE")
		}
		return int(n), nil
	}
	return 0, nodeError(v, "TypeError", fmt.Sprintf("The \"%s\" argument must be of type number. Received %s", name, received(v, val)), "ERR_INVALID_ARG_TYPE")
}

// bCompare is Buffer.prototype.compare: the order of the source range
// against the target range.
func bCompare(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "compare")
	if err != nil {
		return vm.UndefVal(), err
	}

	// The target must be a Uint8Array.
	target := vm.Arg(args, 0)
	t, ok := bytesOf(v, target)
	if !ok {
		msg := "The \"target\" argument must be an instance of Buffer or Uint8Array. Received " + v.DescribeValue(target)
		return vm.UndefVal(), nodeError(v, "TypeError", msg, "ERR_INVALID_ARG_TYPE")
	}

	// Read the target window, within the target's length.
	s := b.ToVec(v)
	tl, sl := uint64(len(t)), uint64(len(s))
	ts, err := rangeArg(v, vm.Arg(args, 1), "targetStart", 0, tl)
	if err != nil {
		return vm.UndefVal(), err
	}
	te, err := rangeArg(v, vm.Arg(args, 2), "targetEnd", len(t), tl)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Read the source window, within the receiver's length.
	ss, err := rangeArg(v, vm.Arg(args, 3), "sourceStart", 0, sl)
	if err != nil {
		return vm.UndefVal(), err
	}
	se, err := rangeArg(v, vm.Arg(args, 4), "sourceEnd", len(s), sl)
	if err != nil {
		return vm.UndefVal(), err
	}

	// A start past its end gives an empty window.
	return vm.NumVal(float64(bytes.Compare(s[min(ss, se):se], t[min(ts, te):te]))), nil
}

// needle is the bytes a search value stands for, as Node's indexOf reads
// it.
func needle(v *vm.VM, val, enc vm.Value) ([]byte, error) {
	switch val.Kind {
	case vm.KindStr:
		e, err := encodingOr(v, enc)
		if err != nil {
			return nil, err
		}
		return encode(v.Text(val.Str), e), nil
	case vm.KindNum:
		return []byte{vm.ToU8(val.Num)}, nil
	}
	if b, ok := bytesOf(v, val); ok {
		return b, nil
	}
	msg := "The \"value\" argument must be one of type number or string or an instance of Buffer or Uint8Array. Received " + v.DescribeValue(val)
	return nil, nodeError(v, "TypeError", msg, "ERR_INVALID_ARG_TYPE")
}

// search is indexOf, lastIndexOf and includes: the first or last index of
// the needle from the byte offset, or -1.
func search(v *vm.VM, this vm.Value, args []vm.Value, name string, last bool) (float64, error) {
	// Copy the receiver's bytes as the haystack.
	b, err := thisBuf(v, this, name)
	if err != nil {
		return 0, err
	}
	hay := b.ToVec(v)

	// A string second argument is the encoding.
	offset, enc := vm.Arg(args, 1), vm.Arg(args, 2)
	if offset.Kind == vm.KindStr {
		offset, enc = vm.UndefVal(), offset
	}
	n, err := needle(v, vm.Arg(args, 0), enc)
	if err != nil {
		return 0, err
	}

	// Resolve the offset: a negative one counts from the end.
	size := float64(len(hay))
	from := 0.0
	if last {
		from = size
	}
	if !offset.IsUndef() {
		x, err := v.ToNumber(offset)
		if err != nil {
			return 0, err
		}
		if !math.IsNaN(x) {
			x = math.Trunc(x)
			switch {
			case x >= 0:
				from = x
			case last:
				from = math.Max(size+x, -1)
			default:
				from = math.Max(size+x, 0)
			}
		}
	}
	if len(n) == 0 {
		return math.Min(from, size), nil
	}
	if len(n) > len(hay) {
		return -1, nil
	}

	// Scan backward from the offset or forward from it.
	maxStart := len(hay) - len(n)
	if last {
		if from < 0 {
			return -1, nil
		}
		for i := int(math.Min(from, float64(maxStart))); i >= 0; i-- {
			if bytes.Equal(hay[i:i+len(n)], n) {
				return float64(i), nil
			}
		}
		return -1, nil
	}
	if from > float64(maxStart) {
		return -1, nil
	}
	for i := int(from); i <= maxStart; i++ {
		if bytes.Equal(hay[i:i+len(n)], n) {
			return float64(i), nil
		}
	}
	return -1, nil
}

// bIndexOf is Buffer.prototype.indexOf.
func bIndexOf(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	i, err := search(v, this, args, "indexOf", false)
	return vm.NumVal(i), err
}

// bLastIndexOf is Buffer.prototype.lastIndexOf.
func bLastIndexOf(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	i, err := search(v, this, args, "lastIndexOf", true)
	return vm.NumVal(i), err
}

// bIncludes is Buffer.prototype.includes.
func bIncludes(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	i, err := search(v, this, args, "includes", false)
	return vm.BoolVal(i >= 0), err
}

// splitOptional reads the optional (offset, length or end, encoding)
// arguments of write and fill: a string in the first or second place is
// the encoding.
func splitOptional(args []vm.Value) (vm.Value, vm.Value, vm.Value) {
	a, b := vm.Arg(args, 1), vm.Arg(args, 2)
	switch {
	case a.Kind == vm.KindStr:
		return vm.UndefVal(), vm.UndefVal(), a
	case b.Kind == vm.KindStr:
		return a, vm.UndefVal(), b
	}
	return a, b, vm.Arg(args, 3)
}

// bWrite is Buffer.prototype.write: the string's bytes at the offset, at
// most length of them and no partial UTF-8 character; it returns the count.
func bWrite(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "write")
	if err != nil {
		return vm.UndefVal(), err
	}

	// The value must be a string.
	str := vm.Arg(args, 0)
	if str.Kind != vm.KindStr {
		msg := "The \"string\" argument must be of type string. Received " + v.DescribeValue(str)
		return vm.UndefVal(), nodeError(v, "TypeError", msg, "ERR_INVALID_ARG_TYPE")
	}

	// Read the offset, the length and then the encoding.
	n := b.Len
	offV, lenV, encV := splitOptional(args)
	offset, err := rangeArg(v, offV, "offset", 0, uint64(n))
	if err != nil {
		return vm.UndefVal(), err
	}
	length, err := rangeArg(v, lenV, "length", n-offset, uint64(n))
	if err != nil {
		return vm.UndefVal(), err
	}
	enc, err := encodingOr(v, encV)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Cut the bytes to the room, then put them.
	data := encode(v.Text(str.Str), enc)
	if room := min(length, n-offset); len(data) > room {
		data = data[:room]
		if enc == encUTF8 {
			for len(data) > 0 && !utf8.Valid(data) {
				data = data[:len(data)-1]
			}
		}
	}
	putBytes(v, b, offset, data)
	return vm.NumVal(float64(len(data))), nil
}

// putBytes writes data into b's bytes from byte offset off, dropping any
// that fall past its end.
func putBytes(v *vm.VM, b jsbytes.Bytes, off int, data []byte) {
	dst := b.Data(v)
	if off < len(dst) {
		copy(dst[off:], data)
	}
}

// bFill is Buffer.prototype.fill: the fill value repeated from offset to
// end; the encoding is read only for a string value.
func bFill(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "fill")
	if err != nil {
		return vm.UndefVal(), err
	}

	// Read the offset, the end and, for a string value, the encoding.
	n := b.Len
	val := vm.Arg(args, 0)
	offV, endV, encV := splitOptional(args)
	offset, err := rangeArg(v, offV, "offset", 0, uint64(n))
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := rangeArg(v, endV, "end", n, uint64(n))
	if err != nil {
		return vm.UndefVal(), err
	}

	// The encoding is read only for a string value.
	enc := encUTF8
	if val.Kind == vm.KindStr {
		if enc, err = encodingOr(v, encV); err != nil {
			return vm.UndefVal(), err
		}
	}

	// Fill the range unless it is empty.
	if offset >= end {
		return this, nil
	}
	data := make([]byte, end-offset)
	if err := fillWith(v, data, val, enc); err != nil {
		return vm.UndefVal(), err
	}
	putBytes(v, b, offset, data)
	return this, nil
}

// bCopy is Buffer.prototype.copy: the source range into the target from
// targetStart, as many bytes as fit; it returns the count.
func bCopy(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Read the receiver.
	b, err := thisBuf(v, this, "copy")
	if err != nil {
		return vm.UndefVal(), err
	}

	// The target must be an object holding bytes; a primitive is not shown.
	const badTarget = "The \"target\" argument must be an instance of Buffer or Uint8Array."
	target := vm.Arg(args, 0)
	if target.Kind != vm.KindObj {
		return vm.UndefVal(), nodeError(v, "TypeError", badTarget, "ERR_INVALID_ARG_TYPE")
	}
	t, ok := jsbytes.AsBytes(v, target)
	if !ok {
		return vm.UndefVal(), nodeError(v, "TypeError", badTarget+" Received "+v.DescribeValue(target), "ERR_INVALID_ARG_TYPE")
	}

	// Read the target start and the source window.
	src := b.ToVec(v)
	ts, err := rangeArg(v, vm.Arg(args, 1), "targetStart", 0, maxCopyArg)
	if err != nil {
		return vm.UndefVal(), err
	}
	ss, err := rangeArg(v, vm.Arg(args, 2), "sourceStart", 0, uint64(len(src)))
	if err != nil {
		return vm.UndefVal(), err
	}
	se := len(src)
	if a := vm.Arg(args, 3); !a.IsUndef() {
		x, err := rangeArg(v, a, "sourceEnd", len(src), maxCopyArg)
		if err != nil {
			return vm.UndefVal(), err
		}
		se = min(x, len(src))
	}

	// Copy as many bytes as fit.
	if ts >= t.Len || ss >= se {
		return vm.NumVal(0), nil
	}
	n := min(se-ss, t.Len-ts)
	putBytes(v, t, ts, src[ss:ss+n])
	return vm.NumVal(float64(n)), nil
}

// swap reverses the byte order of each width-byte group of the receiver.
func swap(v *vm.VM, this vm.Value, width int) (vm.Value, error) {
	// Read the receiver; its byte length must be a multiple of the width.
	b, err := thisBuf(v, this, "swap"+strconv.Itoa(width*8))
	if err != nil {
		return vm.UndefVal(), err
	}
	data := b.Data(v)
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

// bSwap16 is Buffer.prototype.swap16.
func bSwap16(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return swap(v, this, 2)
}

// bSwap32 is Buffer.prototype.swap32.
func bSwap32(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return swap(v, this, 4)
}

// bSwap64 is Buffer.prototype.swap64.
func bSwap64(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return swap(v, this, 8)
}

// builtinNumber is ToNumber without calling program code, as psychoscript's
// builtin_number: a Date gives its time value and any other object the
// number of its builtinString text.
func builtinNumber(v *vm.VM, val vm.Value) (float64, error) {
	// A primitive converts as usual; a Date and a namespace have fixed numbers.
	if val.Kind != vm.KindObj {
		return v.ToNumber(val)
	}
	switch v.Obj(val.Obj).Kind {
	case vm.ObjDate:
		return v.DateOf(val).Time, nil
	case vm.ObjNamespace:
		return math.NaN(), nil
	}
	s, ok, err := builtinString(v, val)
	if err != nil || !ok {
		return math.NaN(), err
	}
	return v.ToNumber(v.StrVal(s))
}

// builtinString is the text of an object without calling program code,
// for the kinds whose text can be a number: an array joins its elements'
// texts, a typed array its numbers, a Buffer its UTF-8, and an error is
// "name: message". It reports false for the kinds whose text is never a
// number.
func builtinString(v *vm.VM, val vm.Value) (string, bool, error) {
	if val.Kind != vm.KindObj {
		s, err := v.ToString(val)
		return s, true, err
	}
	id := val.Obj
	switch v.Obj(id).Kind {
	case vm.ObjArray:
		items, err := arrayItems(v, id)
		if err != nil {
			return "", false, err
		}
		var b strings.Builder
		for i, it := range items {
			if i > 0 {
				b.WriteByte(',')
			}
			if it.IsNullish() {
				continue
			}
			s, ok, err := builtinString(v, it)
			if err != nil {
				return "", false, err
			}
			if !ok {
				s = "[object]"
			}
			b.WriteString(s)
			if b.Len() > vm.MaxStringLen {
				return "", false, v.ThrowRangeError("Invalid string length")
			}
		}
		return b.String(), true, nil
	case vm.ObjBytes:
		bb, _ := jsbytes.AsBytes(v, val)
		switch {
		case !bb.Elem.HasElements():
			return "", false, nil
		case bb.Elem != jsbytes.ElemU8:
			return jsbytes.JoinNums(v, bb, ","), true, nil
		case bb.Buffer:
			return externalText(lossyUTF8(bb.Data(v))), true, nil
		}
		return jsbytes.JoinBytes(bb.Data(v), ","), true, nil
	case vm.ObjError:
		name, msg := "Error", ""
		if n := v.GetObj(id, v.Names.Name); n.Kind == vm.KindStr {
			name = v.Text(n.Str)
		}
		if m := v.GetObj(id, v.Names.Message); m.Kind == vm.KindStr {
			msg = v.Text(m.Str)
		}
		switch {
		case msg == "":
			return name, true, nil
		case name == "":
			return msg, true, nil
		}
		return name + ": " + msg, true, nil
	}
	return "", false, nil
}
