package bytes

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/vm"
)

const (
	b64Std = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	b64URL = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	hexLo  = "0123456789abcdef"
)

// Base64Encode encodes data in standard or URL-safe base64, with optional '=' padding.
func Base64Encode(data []byte, url bool, pad bool) string {
	// Select alphabet and preallocate output builder.
	table := b64Std
	if url {
		table = b64URL
	}
	var out strings.Builder
	out.Grow(((len(data) + 2) / 3) * 4)

	// Encode 3-byte chunks into 4 base64 characters.
	for i := 0; i < len(data); i += 3 {
		rem := len(data) - i
		n := uint32(data[i]) << 16
		if rem > 1 {
			n |= uint32(data[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(data[i+2])
		}
		out.WriteByte(table[(n>>18)&63])
		out.WriteByte(table[(n>>12)&63])
		if rem > 1 {
			out.WriteByte(table[(n>>6)&63])
		} else if pad {
			out.WriteByte('=')
		}
		if rem > 2 {
			out.WriteByte(table[n&63])
		} else if pad {
			out.WriteByte('=')
		}
	}
	return out.String()
}

func b64Val(r rune, urlMode int) (uint32, bool) {
	// urlMode: -1 = either, 0 = standard only, 1 = URL only.
	switch {
	case r >= 'A' && r <= 'Z':
		return uint32(r - 'A'), true
	case r >= 'a' && r <= 'z':
		return uint32(r - 'a' + 26), true
	case r >= '0' && r <= '9':
		return uint32(r - '0' + 52), true
	case r == '+' && urlMode != 1:
		return 62, true
	case r == '/' && urlMode != 1:
		return 63, true
	case r == '-' && urlMode != 0:
		return 62, true
	case r == '_' && urlMode != 0:
		return 63, true
	default:
		return 0, false
	}
}

// Base64Decode implements WHATWG forgiving-base64 decoding (used by atob).
func Base64Decode(text string) ([]byte, bool) {
	// Strip ASCII whitespace and optional trailing '=' padding.
	cleaned := make([]rune, 0, len(text))
	for _, r := range text {
		if r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' {
			continue
		}
		cleaned = append(cleaned, r)
	}
	if len(cleaned)%4 == 0 && len(cleaned) > 0 && cleaned[len(cleaned)-1] == '=' {
		cleaned = cleaned[:len(cleaned)-1]
		if len(cleaned) > 0 && cleaned[len(cleaned)-1] == '=' {
			cleaned = cleaned[:len(cleaned)-1]
		}
	}
	if len(cleaned)%4 == 1 {
		return nil, false
	}

	// Accumulate 6-bit groups into output bytes.
	out := make([]byte, 0, len(cleaned)*3/4)
	var acc uint32
	bits := 0
	for _, r := range cleaned {
		v, ok := b64Val(r, 0)
		if !ok {
			return nil, false
		}
		acc = (acc << 6) | v
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(acc>>bits))
		}
	}
	return out, true
}

// Base64DecodeNode implements lenient Node Buffer base64/base64url decoding,
// accepting either alphabet and stopping at the first invalid character or '='.
func Base64DecodeNode(text string) []byte {
	// Accumulate 6-bit groups, skipping whitespace and stopping on '=' or invalid runes.
	var out []byte
	var acc uint32
	bits := 0
	for _, r := range text {
		if r == '=' {
			break
		}
		v, ok := b64Val(r, -1)
		if !ok {
			if unicode.IsSpace(r) {
				continue
			}
			break
		}
		acc = (acc << 6) | v
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(acc>>bits))
		}
	}
	return out
}

// HexEncode encodes data as a lowercase hexadecimal string.
func HexEncode(data []byte) string {
	out := make([]byte, len(data)*2)
	for i, b := range data {
		out[i*2] = hexLo[b>>4]
		out[i*2+1] = hexLo[b&0x0F]
	}
	return string(out)
}

// Decoder holds configuration for a TextDecoder instance.
type Decoder struct {
	// Encoding is the encoding label.
	Encoding string
	// Fatal makes decoding fail on invalid UTF-8 instead of replacing it.
	Fatal bool
	// IgnoreBOM keeps a leading UTF-8 byte order mark instead of stripping it.
	IgnoreBOM bool
}

// Decode decodes raw bytes into UTF-8 according to the decoder's settings.
func (d Decoder) Decode(raw []byte) (string, error) {
	// Strip UTF-8 BOM unless ignoreBOM is set.
	if !d.IgnoreBOM && len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}
	if utf8.Valid(raw) {
		return string(raw), nil
	}
	if d.Fatal {
		return "", fmt.Errorf("The encoded data was not valid for encoding utf-8")
	}

	// Replace invalid byte sequences with U+FFFD when non-fatal.
	var sb strings.Builder
	sb.Grow(len(raw))
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRune(raw[i:])
		if r == utf8.RuneError && size == 1 {
			sb.WriteRune('\uFFFD')
			i++
			continue
		}
		sb.WriteRune(r)
		i += size
	}
	return sb.String(), nil
}

// DecoderProp returns intrinsic properties (encoding, fatal, ignoreBOM) on a TextDecoder object.
func DecoderProp(m *vm.VM, id vm.ID, key vm.Atom) (vm.Value, bool) {
	o := m.Obj(id)
	if o == nil || o.Kind != vm.ObjDecoder || o.Decoder == nil {
		return vm.Undef(), false
	}
	switch m.Atoms.Text(key) {
	case "encoding":
		return m.StrVal(o.Decoder.Encoding), true
	case "fatal":
		return vm.BoolVal(o.Decoder.Fatal), true
	case "ignoreBOM":
		return vm.BoolVal(o.Decoder.IgnoreBOM), true
	default:
		return vm.Undef(), false
	}
}

func setupEncoding(m *vm.VM) {
	// Register atob and btoa globals.
	m.Global("atob", m.NativeFunction("atob", 1, atobFn, vm.Undef()))
	m.Global("btoa", m.NativeFunction("btoa", 1, btoaFn, vm.Undef()))

	// Register TextEncoder and TextDecoder constructors and methods.
	encProto := m.Alloc(vm.Obj{Proto: m.Realm.ObjectProto, Kind: vm.ObjPlain})
	m.Method(encProto, "encode", 0, textEncoderEncode)
	m.Method(encProto, "encodeInto", 2, textEncoderEncodeInto)
	m.DefineHidden(encProto, m.Atoms.Intern("encoding"), m.StaticStr("utf-8"))
	m.Ctor("TextEncoder", 0, textEncoderCtor(encProto), encProto, vm.Undef())

	// Register decode on the realm's decoder prototype, and the TextDecoder
	// constructor.
	decProto := m.Realm.DecoderProto
	m.Method(decProto, "decode", 0, textDecoderDecode)
	m.Ctor("TextDecoder", 0, textDecoderCtor, decProto, vm.Undef())
}

// invalidBase64Chars is psychoscript's TypeError message when atob is given
// text that is not forgiving base64, or btoa a code point above U+00FF.
const invalidBase64Chars = "The string contains invalid characters."

func atobFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Decode forgiving-base64 into a Latin-1 byte string.
	if len(args) == 0 {
		return vm.Undef(), m.ThrowTypeError("atob requires 1 argument (a string)")
	}
	s, err := m.ToString(args[0])
	if err != nil {
		return vm.Undef(), err
	}
	raw, ok := Base64Decode(s)
	if !ok {
		return vm.Undef(), m.ThrowTypeError(invalidBase64Chars)
	}

	// Each decoded byte is one code unit of the result.
	var sb strings.Builder
	sb.Grow(len(raw))
	for _, b := range raw {
		sb.WriteRune(rune(b))
	}
	return m.StrVal(sb.String()), nil
}

func btoaFn(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Validate all code points fit in Latin-1 (<= 0xFF) before base64 encoding.
	if len(args) == 0 {
		return vm.Undef(), m.ThrowTypeError("btoa requires 1 argument (a string)")
	}
	s, err := m.ToString(args[0])
	if err != nil {
		return vm.Undef(), err
	}
	raw := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			return vm.Undef(), m.ThrowTypeError(invalidBase64Chars)
		}
		raw = append(raw, byte(r))
	}
	return m.StrVal(Base64Encode(raw, false, true)), nil
}

func textEncoderCtor(proto vm.ID) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		// Require 'new'; encoding lives on the prototype.
		if this.Kind != vm.KindUninit {
			return vm.Undef(), m.ThrowTypeError("Constructor TextEncoder requires 'new'.")
		}
		return vm.ObjVal(m.Alloc(vm.Obj{Proto: proto, Kind: vm.ObjPlain})), nil
	}
}

func textEncoderEncode(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	s := ""
	if len(args) > 0 && args[0].Kind != vm.KindUndef {
		var err error
		s, err = m.ToString(args[0])
		if err != nil {
			return vm.Undef(), err
		}
	}
	return NewBytes(m, []byte(s), false), nil
}

func textEncoderEncodeInto(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Convert source text and validate Uint8Array destination.
	s := ""
	if len(args) > 0 && args[0].Kind != vm.KindUndef {
		var err error
		s, err = m.ToString(args[0])
		if err != nil {
			return vm.Undef(), err
		}
	}
	dest, ok := AsTyped(m, vm.Arg(args, 1))
	if !ok || dest.Elem != ElemU8 {
		return vm.Undef(), m.ThrowTypeError("TextEncoder.prototype.encodeInto expects a Uint8Array destination")
	}

	// Write as many whole UTF-8 runes as fit, counting UTF-16 code units read.
	buf := dest.DataMut(m)
	read := 0
	written := 0
	var tmp [4]byte
	for _, r := range s {
		n := utf8.EncodeRune(tmp[:], r)
		if written+n > len(buf) {
			break
		}
		copy(buf[written:written+n], tmp[:n])
		written += n
		if r > 0xFFFF {
			read += 2
		} else {
			read++
		}
	}
	return makeReadWritten(m, read, written), nil
}

func textDecoderCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Parse optional label and options {fatal, ignoreBOM}.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor TextDecoder requires 'new'.")
	}
	label := "utf-8"
	if len(args) > 0 && args[0].Kind != vm.KindUndef {
		s, err := m.ToString(args[0])
		if err != nil {
			return vm.Undef(), err
		}
		label = strings.ToLower(strings.TrimSpace(s))
	}
	switch label {
	case "utf-8", "utf8", "unicode-1-1-utf-8", "unicode11utf8", "unicode20utf8", "x-unicode20utf8":
	default:
		return vm.Undef(), m.ThrowRangeError(fmt.Sprintf("The encoding label provided ('%s') is invalid.", label))
	}

	// Read optional boolean flags from the second argument object.
	fatal := false
	ignoreBOM := false
	if opts := vm.Arg(args, 1); opts.Kind == vm.KindObj {
		fatal = m.Truthy(m.GetObj(opts.Obj, m.Atoms.Intern("fatal")))
		ignoreBOM = m.Truthy(m.GetObj(opts.Obj, m.Atoms.Intern("ignoreBOM")))
	}
	id := m.Alloc(vm.Obj{
		Proto:   m.Realm.DecoderProto,
		Kind:    vm.ObjDecoder,
		Decoder: &vm.DecoderData{Encoding: "utf-8", Fatal: fatal, IgnoreBOM: ignoreBOM},
	})
	return vm.ObjVal(id), nil
}

func textDecoderDecode(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Validate TextDecoder receiver and decode input bytes.
	if this.Kind != vm.KindObj {
		return vm.Undef(), m.ThrowTypeError("TextDecoder.prototype.decode called on incompatible receiver")
	}
	o := m.Obj(this.Obj)
	if o == nil || o.Kind != vm.ObjDecoder || o.Decoder == nil {
		return vm.Undef(), m.ThrowTypeError("TextDecoder.prototype.decode called on incompatible receiver")
	}
	raw, ok := BytesOf(m, vm.Arg(args, 0))
	if !ok {
		if len(args) == 0 || args[0].Kind == vm.KindUndef {
			return m.StaticStr(""), nil
		}
		return vm.Undef(), m.ThrowTypeError("TextDecoder.decode expects an ArrayBuffer or TypedArray")
	}

	// Decode bytes using the configured decoder options.
	d := Decoder{Encoding: o.Decoder.Encoding, Fatal: o.Decoder.Fatal, IgnoreBOM: o.Decoder.IgnoreBOM}
	out, err := d.Decode(raw)
	if err != nil {
		return vm.Undef(), m.ThrowTypeError(err.Error())
	}
	return m.StrVal(out), nil
}
