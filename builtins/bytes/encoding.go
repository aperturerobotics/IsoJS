package bytes

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	psstrings "github.com/aperturerobotics/isojs/strings"
	"github.com/aperturerobotics/isojs/vm"
)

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
	// Strip ASCII whitespace and up to two '=' that end a whole quantum.
	cleaned := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' {
			return -1
		}
		return r
	}, text)
	if len(cleaned)%4 == 0 {
		cleaned = strings.TrimSuffix(cleaned, "=")
		cleaned = strings.TrimSuffix(cleaned, "=")
	}

	// The unpadded decoder rejects stray '=' and non-alphabet bytes and,
	// outside strict mode, discards the trailing bits as the spec does.
	out, err := base64.RawStdEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, false
	}
	return out, true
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
	text := psstrings.LossyUTF8(part)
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
	m.Global("atob", m.BorrowArgs(m.NativeFunction("atob", 1, atobFn, vm.Undef())))
	m.Global("btoa", m.BorrowArgs(m.NativeFunction("btoa", 1, btoaFn, vm.Undef())))

	// Register TextEncoder and TextDecoder constructors and methods.
	encProto := m.Alloc(vm.Obj{Proto: m.Realm.ObjectProto, Kind: vm.ObjPlain})
	m.Realm.EncoderProto = encProto
	m.DefineHidden(encProto, m.Atoms.Intern("encoding"), m.StaticStr("utf-8"))
	m.SetFast(m.BorrowArgs(m.Method(encProto, "encode", 0, textEncoderEncode)), textEncoderEncodeFast)
	m.BorrowArgs(m.Method(encProto, "encodeInto", 2, textEncoderEncodeInto))
	m.BorrowArgs(m.Ctor("TextEncoder", 0, textEncoderCtor(encProto), encProto, vm.Undef()))

	// Register decode on the realm's decoder prototype, and the TextDecoder
	// constructor.
	decProto := m.Realm.DecoderProto
	decoderGetter(m, "encoding", func(d *vm.DecoderData) vm.Value { return m.StaticStr(d.Encoding) })
	decoderGetter(m, "fatal", func(d *vm.DecoderData) vm.Value { return vm.BoolVal(d.Fatal) })
	decoderGetter(m, "ignoreBOM", func(d *vm.DecoderData) vm.Value { return vm.BoolVal(d.IgnoreBOM) })
	m.SetFast(m.BorrowArgs(m.Method(decProto, "decode", 0, textDecoderDecode)), textDecoderDecodeFast)
	m.BorrowArgs(m.Ctor("TextDecoder", 0, textDecoderCtor, decProto, vm.Undef()))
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
	return m.StrVal(vm.Base64Encode(raw, false, true)), nil
}

//go:noinline
func textEncoderCtor(proto vm.ID) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		// Require 'new'; encoding lives on the prototype.
		if this.Kind != vm.KindUninit {
			return vm.Undef(), m.ThrowTypeError("Constructor TextEncoder requires 'new'.")
		}
		return vm.ObjVal(m.Alloc(vm.Obj{Proto: proto, Kind: vm.ObjPlain})), nil
	}
}

// textEncoderEncodeFast is the FastFn for TextEncoder.prototype.encode on a
// single pure-ASCII string argument.
func textEncoderEncodeFast(m *vm.VM, _ vm.Value, args []vm.Value, out *vm.Value) bool {
	// Copy a single pure-ASCII string argument straight into a slab-carved Uint8Array.
	if len(args) != 1 || args[0].Kind != vm.KindStr {
		return false
	}
	text, ok := m.Atoms.ASCIIText(args[0].Str())
	if !ok {
		return false
	}
	buf := m.AllocBytes(len(text))
	copy(buf, text)
	*out = NewBytes(m, buf, false)
	return true
}

func textEncoderEncode(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Copy ASCII strings straight into a slab-carved byte slice.
	if len(args) > 0 && args[0].Kind == vm.KindStr {
		if text, ok := m.Atoms.ASCIIText(args[0].Str()); ok {
			buf := m.AllocBytes(len(text))
			copy(buf, text)
			return NewBytes(m, buf, false), nil
		}
	}

	// Convert general inputs and normalize lone surrogates to UTF-8.
	s := ""
	if len(args) > 0 && args[0].Kind != vm.KindUndef {
		var err error
		s, err = m.ToString(args[0])
		if err != nil {
			return vm.Undef(), err
		}
	}
	return NewBytes(m, []byte(vm.HostText(s)), false), nil
}

func textEncoderEncodeInto(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Copy borrowed arguments before ToString may invoke JavaScript.
	a0, a1 := vm.Arg(args, 0), vm.Arg(args, 1)
	s := ""
	if a0.Kind != vm.KindUndef {
		var err error
		s, err = m.ToString(a0)
		if err != nil {
			return vm.Undef(), err
		}
	}
	dest, ok := AsTyped(m, a1)
	if !ok || dest.Elem != ElemU8 {
		return vm.Undef(), m.ThrowTypeError("TextEncoder.encodeInto expects a Uint8Array, received " + m.DescribeValue(a1) + ".")
	}

	// Write as many whole UTF-8 runes as fit, counting UTF-16 code units read.
	// A lone surrogate is one unit read and writes U+FFFD.
	s = vm.HostText(s)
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
	fn := m.BorrowArgs(m.NativeFunction("get "+name, 0, func(m *vm.VM, this vm.Value, _ []vm.Value, callee vm.ID) (vm.Value, error) {
		if this.Kind == vm.KindObj {
			if o := m.Obj(this.Obj()); o != nil && o.Kind == vm.ObjDecoder && o.Decoder() != nil {
				return get(o.Decoder()), nil
			}
		}
		return vm.Undef(), m.AccessorIncompatible(callee, m.Realm.DecoderProto, name, this)
	}, vm.Undef()))
	m.DefineGetter(m.Realm.DecoderProto, m.Atoms.Intern(name), fn)
}

// thisDecoder is the state of TextDecoder receiver this, or the TypeError
// TextDecoder.prototype.method throws for any other receiver.
func thisDecoder(m *vm.VM, this vm.Value, method string) (*vm.DecoderData, error) {
	if this.Kind == vm.KindObj {
		if o := m.Obj(this.Obj()); o != nil && o.Kind == vm.ObjDecoder && o.Decoder() != nil {
			return o.Decoder(), nil
		}
	}
	return nil, m.ThrowIncompatible("TextDecoder.prototype."+method, this)
}

// utf8Labels are the WHATWG labels of UTF-8, the only encoding decoded.
var utf8Labels = []string{"unicode-1-1-utf-8", "unicode11utf8", "unicode20utf8", "utf-8", "utf8", "x-unicode20utf8"}

func textDecoderCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Copy borrowed arguments before ToString may invoke JavaScript.
	lv, opts := vm.Arg(args, 0), vm.Arg(args, 1)
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor TextDecoder requires 'new'.")
	}
	label := "utf-8"
	if lv.Kind != vm.KindUndef {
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
	var r optionReads
	fatal, ignoreBOM := false, false
	if opts.Kind == vm.KindObj {
		fatal = r.flag(m, opts.Obj(), "fatal")
		ignoreBOM = r.flag(m, opts.Obj(), "ignoreBOM")
	}
	id := m.NewDecoder("utf-8", fatal, ignoreBOM)
	return r.result(m, vm.ObjVal(id))
}

// optionReads reads options as psychoscript's get_obj does in a built-in
// outside with_reads: a program getter is not called, reads as undefined and
// records the first such key, and once the built-in has finished its work
// with that value, the call fails with the unreachable accessor TypeError
// instead of returning, as checked_native does.
type optionReads struct {
	fault   vm.Atom
	faulted bool
}

// flag reads option name of object id as a boolean.
func (r *optionReads) flag(m *vm.VM, id vm.ID, name string) bool {
	key := m.Atoms.Intern(name)
	if m.ProgramGetter(id, key) {
		if !r.faulted {
			r.fault, r.faulted = key, true
		}
		return false
	}
	return m.Truthy(m.GetObj(id, key))
}

// result is the built-in's result v, or the fault a read recorded.
func (r *optionReads) result(m *vm.VM, v vm.Value) (vm.Value, error) {
	if r.faulted {
		return vm.Undef(), m.UnreachableAccessor(r.fault)
	}
	return v, nil
}

// textDecoderDecodeFast is the FastFn for TextDecoder.prototype.decode on a
// single pure-ASCII buffer or view with no options and no queued bytes.
func textDecoderDecodeFast(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Validate the decoder receiver and single-argument call shape.
	if len(args) != 1 || this.Kind != vm.KindObj {
		return false
	}
	o := m.Obj(this.Obj())
	if o == nil || o.Kind != vm.ObjDecoder {
		return false
	}
	d := o.Decoder()
	if d == nil || len(d.Queued) != 0 {
		return false
	}

	// Decode pure-ASCII byte slices directly without a Go string intermediate.
	b, ok := AsBytes(m, args[0])
	if !ok {
		return false
	}
	chunk := b.Data(m)
	if !bytesAllASCII(chunk) {
		return false
	}
	d.Seen = false
	*out = m.StrValASCIIBytes(chunk)
	return true
}

func textDecoderDecode(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Check the receiver, then take the input's bytes: undefined is none,
	// and anything that is not an ArrayBuffer or a view is refused.
	d, err := thisDecoder(m, this, "decode")
	if err != nil {
		return vm.Undef(), err
	}
	input := vm.Arg(args, 0)
	var chunk []byte
	b, ok := AsBytes(m, input)
	if ok {
		chunk = b.Data(m)
	}
	if !ok && input.Kind != vm.KindUndef {
		return vm.Undef(), m.ThrowTypeError("TextDecoder.decode expects an ArrayBuffer or a Uint8Array, received " + m.DescribeValue(input) + ".")
	}

	// Read the stream option: undefined and null are off, an object's
	// stream is read as a boolean, and anything else is refused.
	var r optionReads
	stream := false
	switch opts := vm.Arg(args, 1); opts.Kind {
	case vm.KindUndef, vm.KindNull:
	case vm.KindObj:
		if len(chunk) > 0 && optionLookupMayRunJS(m, opts.Obj(), m.Atoms.Intern("stream")) {
			chunk = append([]byte(nil), chunk...)
		}
		stream = r.flag(m, opts.Obj(), "stream")
	default:
		return vm.Undef(), m.ThrowTypeError("TextDecoder.decode expects an options object.")
	}

	// Fast path: non-streaming pure-ASCII bytes with no queued state need no
	// BOM strip, surrogate scan, or intermediate Go string allocation.
	if !stream && len(d.Queued) == 0 && bytesAllASCII(chunk) {
		d.Seen = false
		return r.result(m, m.StrValASCIIBytes(chunk))
	}

	// Decode the chunk with the decoder's state.
	out, err := DecodeChunk(d, chunk, stream)
	if err != nil {
		return vm.Undef(), m.ThrowTypeError(err.Error())
	}
	return r.result(m, m.StrVal(ExternalText(out)))
}

// optionLookupMayRunJS reports whether reading key from id may invoke a Proxy
// trap or getter anywhere on its prototype chain.
func optionLookupMayRunJS(m *vm.VM, id vm.ID, key vm.Atom) bool {
	for cur := id; cur != vm.NoID; {
		o := m.Heap.Get(cur)
		if o.Proxy() != nil {
			return true
		}
		if p, ok := o.Props.Get(key); ok {
			return m.Heap.Getter(p) != nil
		}
		cur = o.Proto
	}
	return false
}

// bytesAllASCII reports whether every byte in b is in 0x00..0x7F.
func bytesAllASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}
