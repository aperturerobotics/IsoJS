package bytes

import (
	"errors"
	"fmt"
	"slices"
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

// DecodeChunk decodes chunk with d's options as psychoscript's
// decoder_decode does: bytes queued by the previous streamed call come
// first, a streamed call keeps an incomplete trailing sequence queued for
// the next, malformed input is replaced by U+FFFD per maximal subpart or,
// when d is fatal, is an error, and a leading byte order mark is dropped
// unless d ignores it or a streamed call already produced text.
func DecodeChunk(d *vm.DecoderData, chunk []byte, stream bool) (string, error) {
	// Join the queued bytes, copying only when some are queued, and cut the
	// chunk at the stream boundary.
	data := chunk
	if len(d.Queued) > 0 {
		data = append(d.Queued, chunk...)
	}
	end, bad := len(data), false
	if stream {
		end, bad = streamBoundary(data, d.Fatal)
	}
	d.Queued = append([]byte(nil), data[end:]...)
	strip := !d.IgnoreBOM && !d.Seen
	if !stream {
		d.Seen = false
	}
	if bad {
		return "", errInvalidUTF8
	}

	// Decode the part before the boundary.
	part := data[:end]
	if d.Fatal && !utf8.Valid(part) {
		return "", errInvalidUTF8
	}
	text := LossyUTF8(part)
	if stream && text != "" {
		d.Seen = true
	}
	if strip {
		text = strings.TrimPrefix(text, "\uFEFF")
	}
	return text, nil
}

// errInvalidUTF8 is a fatal decoder's malformed input.
var errInvalidUTF8 = errors.New("TextDecoder.decode: the input is not valid utf-8.")

// streamBoundary is where a streamed chunk can be decoded up to: before an
// incomplete trailing sequence, or, when fatal, just past the first
// malformed byte, which bad reports. A lossy decoder looks only at the last
// three bytes, the longest incomplete sequence.
func streamBoundary(data []byte, fatal bool) (end int, bad bool) {
	next := 0
	if !fatal {
		next = max(len(data)-3, 0)
	}
	for next < len(data) {
		// An ASCII byte stands alone; a byte that cannot lead is malformed.
		start, lead := next, data[next]
		next++
		if lead < 0x80 {
			continue
		}
		if lead < 0xC2 || lead > 0xF4 {
			if fatal {
				return next, true
			}
			continue
		}

		// Walk the continuation bytes the lead admits.
		width := 4
		switch {
		case lead < 0xE0:
			width = 2
		case lead < 0xF0:
			width = 3
		}
		lo, hi := byte(0x80), byte(0xBF)
		switch lead {
		case 0xE0:
			lo = 0xA0
		case 0xF0:
			lo = 0x90
		case 0xED:
			hi = 0x9F
		case 0xF4:
			hi = 0x8F
		}
		for next < start+width {
			if next == len(data) {
				return start, false
			}
			if b := data[next]; b < lo || b > hi {
				if fatal {
					return next, true
				}
				break
			}
			next++
			lo, hi = 0x80, 0xBF
		}
	}
	return next, false
}

func setupEncoding(m *vm.VM) {
	// Register atob and btoa globals.
	m.Global("atob", m.NativeFunction("atob", 1, atobFn, vm.Undef()))
	m.Global("btoa", m.NativeFunction("btoa", 1, btoaFn, vm.Undef()))

	// Register TextEncoder and TextDecoder constructors and methods.
	encProto := m.Alloc(vm.Obj{Proto: m.Realm.ObjectProto, Kind: vm.ObjPlain})
	m.Realm.EncoderProto = encProto
	m.Method(encProto, "encode", 0, textEncoderEncode)
	m.Method(encProto, "encodeInto", 2, textEncoderEncodeInto)
	m.DefineHidden(encProto, m.Atoms.Intern("encoding"), m.StaticStr("utf-8"))
	m.Ctor("TextEncoder", 0, textEncoderCtor(encProto), encProto, vm.Undef())

	// Register decode on the realm's decoder prototype, and the TextDecoder
	// constructor.
	decProto := m.Realm.DecoderProto
	decoderGetter(m, "encoding", func(d *vm.DecoderData) vm.Value { return m.StaticStr(d.Encoding) })
	decoderGetter(m, "fatal", func(d *vm.DecoderData) vm.Value { return vm.BoolVal(d.Fatal) })
	decoderGetter(m, "ignoreBOM", func(d *vm.DecoderData) vm.Value { return vm.BoolVal(d.IgnoreBOM) })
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
		return vm.Undef(), m.ThrowTypeError("TextEncoder.encodeInto expects a Uint8Array, received " + m.DescribeValue(vm.Arg(args, 1)) + ".")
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

// decoderGetter defines TextDecoder.prototype's accessor name, which reads
// get from a TextDecoder receiver and refuses any other.
func decoderGetter(m *vm.VM, name string, get func(d *vm.DecoderData) vm.Value) {
	fn := m.NativeFunction("get "+name, 0, func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		d, err := thisDecoder(m, this, name)
		if err != nil {
			return vm.Undef(), err
		}
		return get(d), nil
	}, vm.Undef())
	m.DefineGetter(m.Realm.DecoderProto, m.Atoms.Intern(name), fn)
}

// thisDecoder is the state of TextDecoder receiver this, or the TypeError
// TextDecoder.prototype.method throws for any other receiver.
func thisDecoder(m *vm.VM, this vm.Value, method string) (*vm.DecoderData, error) {
	if this.Kind == vm.KindObj {
		if o := m.Obj(this.Obj); o != nil && o.Kind == vm.ObjDecoder && o.Decoder != nil {
			return o.Decoder, nil
		}
	}
	return nil, m.ThrowIncompatible("TextDecoder.prototype."+method, this)
}

// utf8Labels are the WHATWG labels of UTF-8, the only encoding decoded.
var utf8Labels = []string{"unicode-1-1-utf-8", "unicode11utf8", "unicode20utf8", "utf-8", "utf8", "x-unicode20utf8"}

func textDecoderCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require new, then match the label, trimmed of ASCII whitespace and
	// lowercased, against UTF-8's.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor TextDecoder requires 'new'.")
	}
	label := "utf-8"
	if lv := vm.Arg(args, 0); lv.Kind != vm.KindUndef {
		s, err := m.ToString(lv)
		if err != nil {
			return vm.Undef(), err
		}
		label = strings.ToLower(strings.Trim(s, " \t\n\f\r"))
	}
	if !slices.Contains(utf8Labels, label) {
		return vm.Undef(), m.ThrowRangeError(fmt.Sprintf("The \"%s\" encoding is not supported; only UTF-8 is.", label))
	}

	// Read the fatal and ignoreBOM flags from an options object.
	fatal, ignoreBOM := false, false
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
	// Check the receiver, then take the input's bytes: undefined is none,
	// and anything that is not an ArrayBuffer or a view is refused.
	d, err := thisDecoder(m, this, "decode")
	if err != nil {
		return vm.Undef(), err
	}
	input := vm.Arg(args, 0)
	chunk, ok := BytesOf(m, input)
	if !ok && input.Kind != vm.KindUndef {
		return vm.Undef(), m.ThrowTypeError("TextDecoder.decode expects an ArrayBuffer or a Uint8Array, received " + m.DescribeValue(input) + ".")
	}

	// Read the stream option: undefined and null are off, an object's
	// stream is read as a boolean, and anything else is refused.
	stream := false
	switch opts := vm.Arg(args, 1); opts.Kind {
	case vm.KindUndef, vm.KindNull:
	case vm.KindObj:
		stream = m.Truthy(m.GetObj(opts.Obj, m.Atoms.Intern("stream")))
	default:
		return vm.Undef(), m.ThrowTypeError("TextDecoder.decode expects an options object.")
	}

	// Decode the chunk with the decoder's state.
	out, err := DecodeChunk(d, chunk, stream)
	if err != nil {
		return vm.Undef(), m.ThrowTypeError(err.Error())
	}
	return m.StrVal(ExternalText(out)), nil
}
