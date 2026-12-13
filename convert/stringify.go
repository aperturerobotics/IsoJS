package convert

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strconv"
	stdstrings "strings"
	"unicode/utf16"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

const (
	maxRevisits      uint32 = 2048
	allowMapMinCount        = 8
	hexDigits               = "0123456789abcdef"
)

type textBuf interface {
	// Write appends raw bytes.
	Write([]byte) (int, error)
	// WriteByte appends one byte.
	WriteByte(byte) error
	// WriteString appends a string.
	WriteString(string) (int, error)
	// WriteRune appends one rune.
	WriteRune(rune) (int, error)
}

// Stringify configures JSON.stringify indentation, replacer callback, and
// property allow-list.
type Stringify struct {
	// Indent is the per level indentation text.
	Indent string
	// ReplacerFn is the replacer function, or nil when none was given.
	ReplacerFn *rt.Value
	// Allow lists the property names the output is restricted to.
	Allow []pstr.Atom
}

type walkMode struct {
	restart  bool
	stamp    uint32
	revisits uint32
	maxDepth int
}

func newWalkMode(vm *rt.VM) *walkMode {
	return &walkMode{
		stamp:    vm.StartJSONWalk(),
		maxDepth: ValueDepth(vm),
	}
}

func (m *walkMode) revisited(vm *rt.VM, id rt.ID) bool {
	// Track shared-reference revisits using per-object walk stamps.
	// Functions and promises are never counted: a promise restarts the walk anyway.
	obj := &vm.Heap[id]
	if obj.JSONStamp != m.stamp {
		obj.JSONStamp = m.stamp
		return false
	}
	if obj.IsCallable() || obj.Kind == rt.KindPromise {
		return false
	}
	m.revisits++
	return m.revisits >= maxRevisits
}

// StringifyValue runs the fast native JSON.stringify walk.
// When needsWalk is true, the caller should fall back to EnterStringify.
// When ok is false (and needsWalk is false), the top-level value serialized to undefined.
func StringifyValue(vm *rt.VM, v rt.Value, opts Stringify) (out string, ok bool, needsWalk bool, thrown *rt.Value) {
	// Replacers and property allow-lists always use the general walk.
	if opts.ReplacerFn != nil || opts.Allow != nil {
		return "", false, true, nil
	}
	mode := newWalkMode(vm)
	var buf bytes.Buffer
	var stack []rt.ID
	written, err := writeJSON(vm, &buf, Key{Kind: KeyEmpty}, v, &opts, mode, &stack, "")

	// Return the failure, a restart request or the empty result before the
	// finished text.
	if err != nil {
		return "", false, false, err
	}
	if mode.restart {
		return "", false, true, nil
	}
	if !written {
		return "", false, false, nil
	}
	return buf.String(), true, false, nil
}

// EnterStringify executes the general JSON.stringify walk supporting replacer
// functions, property allow-lists, custom toJSON methods, and program getters.
func EnterStringify(vm *rt.VM, _ rt.ID, v rt.Value, opts Stringify) (rt.Value, *rt.Value) {
	// Create the root wrapper holder {"": v} per ECMAScript SerializeJSONProperty.
	holder := vm.NewObject()
	emptyAtom := vm.Atoms.InternStatic("")
	vm.Define(holder, emptyAtom, v)

	// Walk the root value into a buffer, returning undefined when nothing was
	// written.
	var out bytes.Buffer
	var stack []rt.ID
	written, thrown := walkJSON(vm, &out, rt.ObjVal(holder), Key{Kind: KeyEmpty}, v, &opts, &stack, "", WalkDepth(vm))
	if thrown != nil {
		return rt.Undef(), thrown
	}
	if !written {
		return rt.Undef(), nil
	}
	text := out.String()
	if TextTooLong(text) {
		err := vm.RangeError("Invalid string length")
		return rt.Undef(), &err
	}
	return vm.StringVal(text), nil
}

func walkJSON(
	vm *rt.VM,
	out *bytes.Buffer,
	holder rt.Value,
	key Key,
	v rt.Value,
	opts *Stringify,
	stack *[]rt.ID,
	gap string,
	maxDepth int,
) (bool, *rt.Value) {
	// Enforce walk depth, invoke toJSON, and apply replacer if configured.
	if len(*stack) > maxDepth {
		err := vm.RangeError(fmt.Sprintf("Value exceeds the maximum depth of %d.", maxDepth))
		return false, &err
	}
	var thrown *rt.Value
	v, thrown = applyToJSON(vm, v, key, nil)
	if thrown != nil {
		return false, thrown
	}
	if opts.ReplacerFn != nil {
		kv := keyValue(vm, key)
		v, thrown = vm.Call(*opts.ReplacerFn, holder, []rt.Value{kv, v})
		if thrown != nil {
			return false, thrown
		}
	}

	// Walk an object by its fields, or write a primitive directly.
	if v.Tag == rt.ValObj {
		return walkJSONObj(vm, out, v.ID, opts, stack, gap, maxDepth)
	}
	return writePrimitiveJSON(vm, out, v)
}

func writePrimitiveJSON(vm *rt.VM, out *bytes.Buffer, v rt.Value) (bool, *rt.Value) {
	// Serialize non-object values per JSON.stringify rules.
	switch v.Tag {
	case rt.ValNull:
		out.WriteString("null")
		return true, nil
	case rt.ValBool:
		if v.B {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
		return true, nil
	case rt.ValNum:
		writeNumber(out, v.Num)
		return true, nil
	case rt.ValStr:
		quoteStr(vm, out, v.ID)
		return true, nil
	case rt.ValSym:
		out.WriteString("{}")
		return true, nil
	case rt.ValBig:
		err := vm.BigIntJSONError()
		return false, &err
	default:
		return false, nil
	}
}

func walkJSONObj(
	vm *rt.VM,
	out *bytes.Buffer,
	id rt.ID,
	opts *Stringify,
	stack *[]rt.ID,
	gap string,
	maxDepth int,
) (bool, *rt.Value) {
	// Skip callables, check circularity, and serialize arrays or objects.
	obj := &vm.Heap[id]
	if obj.IsCallable() {
		return false, nil
	}
	if slices.Contains(*stack, id) {
		err := vm.TypeError("Converting circular structure to JSON")
		return false, &err
	}
	*stack = append(*stack, id)
	defer func() { *stack = (*stack)[:len(*stack)-1] }()

	// Walk an array or object with the extended indentation.
	inner := gap + opts.Indent
	if obj.Kind == rt.KindArray {
		return true, walkJSONArray(vm, out, id, opts, stack, gap, inner, maxDepth)
	}
	return true, walkJSONObject(vm, out, id, opts, stack, gap, inner, maxDepth)
}

func walkJSONArray(
	vm *rt.VM,
	out *bytes.Buffer,
	id rt.ID,
	opts *Stringify,
	stack *[]rt.ID,
	gap, inner string,
	maxDepth int,
) *rt.Value {
	// Format array elements with optional pretty-print indentation.
	length := len(vm.Heap[id].Items)
	if length == 0 {
		out.WriteString("[]")
		return nil
	}
	out.WriteByte('[')
	for i := 0; i < length; i++ {
		if i > 0 {
			out.WriteByte(',')
		}
		if opts.Indent != "" {
			out.WriteByte('\n')
			out.WriteString(inner)
		}
		item := arrayItem(vm, id, i)
		written, thrown := walkJSON(vm, out, rt.ObjVal(id), Key{Kind: KeyIndex, Index: i}, item, opts, stack, inner, maxDepth)
		if thrown != nil {
			return thrown
		}
		if !written {
			out.WriteString("null")
		}
	}
	if opts.Indent != "" {
		out.WriteByte('\n')
		out.WriteString(gap)
	}
	out.WriteByte(']')
	return nil
}

func walkJSONObject(
	vm *rt.VM,
	out *bytes.Buffer,
	id rt.ID,
	opts *Stringify,
	stack *[]rt.ID,
	gap, inner string,
	maxDepth int,
) *rt.Value {
	// Enumerate allow-listed or own keys, rolling back the prefix if a value is omitted.
	entries, thrown := jsonEntries(vm, id, opts.Allow)
	if thrown != nil {
		return thrown
	}
	out.WriteByte('{')
	first := true
	for _, entry := range entries {
		mark := out.Len()
		writeFieldPrefix(vm, out, entry.key, first, opts.Indent, inner)
		written, err := walkJSON(vm, out, rt.ObjVal(id), Key{Kind: KeyAtom, Atom: entry.key}, entry.val, opts, stack, inner, maxDepth)
		if err != nil {
			return err
		}
		if !written {
			out.Truncate(mark)
			continue
		}
		first = false
	}
	if !first && opts.Indent != "" {
		out.WriteByte('\n')
		out.WriteString(gap)
	}
	out.WriteByte('}')
	return nil
}

func writeFieldPrefix(vm *rt.VM, out *bytes.Buffer, key pstr.Atom, first bool, indent, inner string) {
	// Write comma, indentation, quoted property key, and colon directly into out.
	if !first {
		out.WriteByte(',')
	}
	if indent != "" {
		out.WriteByte('\n')
		out.WriteString(inner)
	}
	quoteStr(vm, out, vm.Atoms.AtomStr(key))
	out.WriteByte(':')
	if indent != "" {
		out.WriteByte(' ')
	}
}

func nativeToJSON(vm *rt.VM, f rt.Value) bool {
	// Allow only built-in Date or URL prototype toJSON methods on the fast path.
	fid, ok := f.AsObj()
	if !ok {
		return false
	}
	for _, proto := range []rt.ID{vm.DateProtoID, vm.URLProtoID} {
		if proto == 0 {
			continue
		}
		pfn := vm.Peek(proto, vm.Names.ToJSON)
		if pid, ok := pfn.AsObj(); ok && pid == fid {
			return true
		}
	}
	return false
}

func applyToJSON(vm *rt.VM, v rt.Value, key Key, mode *walkMode) (rt.Value, *rt.Value) {
	// Look up toJSON on objects (excluding functions/promises/namespaces) and invoke it.
	if v.Tag == rt.ValObj {
		id := v.ID
		switch vm.Heap[id].Kind {
		case rt.KindPromise, rt.KindClosure, rt.KindNative, rt.KindBound, rt.KindNamespace:
			return v, nil
		}
		f, thrown := vm.GetObj(id, vm.Names.ToJSON)
		if thrown != nil {
			return rt.Undef(), thrown
		}
		if vm.IsCallable(f) {
			if mode != nil && !nativeToJSON(vm, f) {
				mode.restart = true
				return rt.Undef(), nil
			}
			kv := keyValue(vm, key)
			return vm.Call(f, v, []rt.Value{kv})
		}
	}
	return v, nil
}

func writeJSON(
	vm *rt.VM,
	out *bytes.Buffer,
	key Key,
	v rt.Value,
	opts *Stringify,
	mode *walkMode,
	stack *[]rt.ID,
	gap string,
) (bool, *rt.Value) {
	// Bail out early if a nested step requested restarting on the general walk.
	if mode.restart {
		return false, nil
	}
	if len(*stack) > mode.maxDepth {
		err := vm.RangeError(fmt.Sprintf("Value exceeds the maximum depth of %d.", mode.maxDepth))
		return false, &err
	}
	if v.Tag == rt.ValBig {
		if vm.BigIntHasToJSON {
			mode.restart = true
			return false, nil
		}
		err := vm.BigIntJSONError()
		return false, &err
	}
	if id, ok := v.AsObj(); ok {
		if mode.revisited(vm, id) {
			mode.restart = true
			return false, nil
		}
		o := &vm.Heap[id]
		if o.Flags&rt.FlagAccessors != 0 ||
			vm.HasProgramGetter(id, vm.Names.ToJSON) ||
			(o.Kind == rt.KindError && (vm.HasProgramGetter(id, vm.Names.Name) || vm.HasProgramGetter(id, vm.Names.Message))) {
			mode.restart = true
			return false, nil
		}
	}

	// Apply toJSON and the replacer, stopping when the walk must restart.
	var thrown *rt.Value
	v, thrown = applyToJSON(vm, v, key, mode)
	if thrown != nil {
		return false, thrown
	}
	if mode.restart {
		return false, nil
	}

	// Write the object or primitive and enforce the maximum string length.
	var written bool
	if v.Tag == rt.ValObj {
		written, thrown = writeJSONObj(vm, out, v.ID, opts, mode, stack, gap)
	} else {
		written, thrown = writePrimitiveJSON(vm, out, v)
	}
	if thrown != nil || !written {
		return written, thrown
	}
	if out.Len() > rt.MaxStringLen {
		err := vm.RangeError("Invalid string length")
		return false, &err
	}
	return true, nil
}

func writeJSONObj(
	vm *rt.VM,
	out *bytes.Buffer,
	id rt.ID,
	opts *Stringify,
	mode *walkMode,
	stack *[]rt.ID,
	gap string,
) (bool, *rt.Value) {
	// Handle callables, promises, cycles, and depth bounds on the fast path.
	o := &vm.Heap[id]
	if o.IsCallable() {
		return false, nil
	}
	if o.Kind == rt.KindPromise {
		mode.restart = true
		return false, nil
	}
	if slices.Contains(*stack, id) {
		err := vm.TypeError("Converting circular structure to JSON")
		return false, &err
	}
	if len(*stack) > maxJSONDepth {
		err := vm.RangeError("Maximum call stack size exceeded")
		return false, &err
	}

	// Track the object on the active stack for the duration of the walk.
	*stack = append(*stack, id)
	defer func() { *stack = (*stack)[:len(*stack)-1] }()

	// Write items or fields according to the object's kind and enforce the maximum
	// string length.
	inner := gap + opts.Indent
	if o.Kind == rt.KindArray {
		if err := writeItems(vm, out, id, opts, mode, stack, gap, inner); err != nil {
			return false, err
		}
	} else {
		if err := writeFields(vm, out, id, opts, mode, stack, gap, inner); err != nil {
			return false, err
		}
	}
	if out.Len() > rt.MaxStringLen {
		err := vm.RangeError("Invalid string length")
		return false, &err
	}
	return true, nil
}

func writeItems(
	vm *rt.VM,
	out *bytes.Buffer,
	id rt.ID,
	opts *Stringify,
	mode *walkMode,
	stack *[]rt.ID,
	gap, inner string,
) *rt.Value {
	// Write dense array elements with null for omitted values.
	length := len(vm.Heap[id].Items)
	if length == 0 {
		out.WriteString("[]")
		return nil
	}
	out.WriteByte('[')
	for i := 0; i < length; i++ {
		if i > 0 {
			out.WriteByte(',')
		}
		if opts.Indent != "" {
			out.WriteByte('\n')
			out.WriteString(inner)
		}
		written, err := writeJSON(vm, out, Key{Kind: KeyIndex, Index: i}, arrayItem(vm, id, i), opts, mode, stack, inner)
		if err != nil {
			return err
		}
		if mode.restart {
			return nil
		}
		if !written {
			out.WriteString("null")
		}
	}
	if opts.Indent != "" {
		out.WriteByte('\n')
		out.WriteString(gap)
	}
	out.WriteByte(']')
	return nil
}

func writeFields(
	vm *rt.VM,
	out *bytes.Buffer,
	id rt.ID,
	opts *Stringify,
	mode *walkMode,
	stack *[]rt.ID,
	gap, inner string,
) *rt.Value {
	// Write own enumerable properties directly, truncating omitted entries.
	entries, thrown := jsonEntries(vm, id, nil)
	if thrown != nil {
		return thrown
	}
	out.WriteByte('{')
	first := true
	for _, e := range entries {
		mark := out.Len()
		writeFieldPrefix(vm, out, e.key, first, opts.Indent, inner)
		written, err := writeJSON(vm, out, Key{Kind: KeyAtom, Atom: e.key}, e.val, opts, mode, stack, inner)
		if err != nil {
			return err
		}
		if mode.restart {
			return nil
		}
		if !written {
			out.Truncate(mark)
			continue
		}
		first = false
	}
	if !first && opts.Indent != "" {
		out.WriteByte('\n')
		out.WriteString(gap)
	}
	out.WriteByte('}')
	return nil
}

type jsonEntry struct {
	key pstr.Atom
	val rt.Value
}

func jsonEntries(vm *rt.VM, id rt.ID, allow []pstr.Atom) ([]jsonEntry, *rt.Value) {
	// An error serializes its name and message first, then its other own
	// entries; plain objects their own entries; other kinds have none. With a
	// property list, only the listed keys present among those, in list order.
	var entries []jsonEntry
	switch vm.Heap[id].Kind {
	case rt.KindError:
		name, message := ErrorParts(vm, id)
		nk, mk := vm.Names.Name, vm.Names.Message
		entries = append(entries,
			jsonEntry{key: nk, val: vm.StringVal(name)},
			jsonEntry{key: mk, val: vm.StringVal(message)})
		for _, e := range vm.OwnEntries(id) {
			if e.Key != nk && e.Key != mk {
				entries = append(entries, jsonEntry{key: e.Key, val: e.Value})
			}
		}
	case rt.KindOrdinary, rt.KindHostItems, rt.KindArguments:
		// Accessors are read through their getters; the fast path never
		// reaches them because it restarts on any accessor-bearing object.
		props := append([]rt.Property(nil), vm.Heap[id].Props...)
		for _, p := range props {
			if p.Flags&rt.PropEnumerable == 0 || rt.IsSymbol(p.Key) {
				continue
			}
			v := p.Value
			if p.Flags&rt.PropAccessor != 0 {
				var thrown *rt.Value
				if v, thrown = vm.GetObj(id, p.Key); thrown != nil {
					return nil, thrown
				}
			}
			entries = append(entries, jsonEntry{key: p.Key, val: v})
		}
	}
	if allow == nil {
		return entries, nil
	}
	out := make([]jsonEntry, 0, min(len(allow), len(entries)))
	if len(allow) > allowMapMinCount && len(entries) > allowMapMinCount {
		byKey := make(map[pstr.Atom]rt.Value, len(entries))
		for _, e := range entries {
			if _, exists := byKey[e.key]; !exists {
				byKey[e.key] = e.val
			}
		}
		for _, a := range allow {
			if v, ok := byKey[a]; ok {
				out = append(out, jsonEntry{key: a, val: v})
			}
		}
		return out, nil
	}
	for _, a := range allow {
		for _, e := range entries {
			if e.key == a {
				out = append(out, e)
				break
			}
		}
	}
	return out, nil
}

func arrayItem(vm *rt.VM, id rt.ID, i int) rt.Value {
	items := vm.Heap[id].Items
	if i < 0 || i >= len(items) || items[i].Tag == rt.ValUninit {
		return rt.Undef()
	}
	return items[i]
}

func writeNumber(out textBuf, n float64) {
	// Format finite safe integers quickly, other finite numbers via WriteNum, and NaN/Inf as null.
	if math.IsNaN(n) || math.IsInf(n, 0) {
		out.WriteString("null")
		return
	}
	if math.Trunc(n) == n && math.Abs(n) < 9007199254740992.0 {
		if n == 0 {
			out.WriteByte('0')
			return
		}
		var buf [24]byte
		out.Write(strconv.AppendInt(buf[:0], int64(n), 10))
		return
	}
	var tmp stdstrings.Builder
	pstr.WriteNum(&tmp, n)
	out.WriteString(tmp.String())
}

// Quote appends a JSON-quoted string to out, escaping control characters and
// any unpaired UTF-16 surrogates encoded in carrier text.
func Quote(out *stdstrings.Builder, s string) {
	if pstr.HasMark(s) {
		quoteUnits(out, s)
		return
	}
	quotePlain(out, s)
}

// quoteStr appends the JSON-quoted form of string id (a ValStr payload).
func quoteStr(vm *rt.VM, out textBuf, id uint32) {
	if vm.Atoms.IsWTF(id) {
		quoteUnits(out, vm.Text(id))
		return
	}
	quotePlain(out, vm.Text(id))
}

func writeHexEscape(out textBuf, u uint16) {
	// Format a 16-bit code unit as a lowercase \uXXXX JSON escape.
	var buf [6]byte
	buf[0] = '\\'
	buf[1] = 'u'
	buf[2] = hexDigits[(u>>12)&0xF]
	buf[3] = hexDigits[(u>>8)&0xF]
	buf[4] = hexDigits[(u>>4)&0xF]
	buf[5] = hexDigits[u&0xF]
	out.Write(buf[:])
}

func pushCharTo(out textBuf, c rune) {
	out.WriteRune(c)
	if c == pstr.Mark {
		out.WriteRune(pstr.Mark)
	}
}

func quotePlain(out textBuf, s string) {
	// Batch-copy unescaped spans and escape quotes, backslashes, and control bytes.
	out.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		var esc string
		switch b {
		case '"':
			esc = "\\\""
		case '\\':
			esc = "\\\\"
		case '\n':
			esc = "\\n"
		case '\r':
			esc = "\\r"
		case '\t':
			esc = "\\t"
		case 0x08:
			esc = "\\b"
		case 0x0c:
			esc = "\\f"
		default:
			if b >= 0x20 {
				continue
			}
		}
		out.WriteString(s[start:i])
		if esc != "" {
			out.WriteString(esc)
		} else {
			writeHexEscape(out, uint16(b))
		}
		start = i + 1
	}
	out.WriteString(s[start:])
	out.WriteByte('"')
}

func quoteUnits(out textBuf, s string) {
	// Decode carrier UTF-16 units so unpaired surrogates emit \uXXXX escapes.
	out.WriteByte('"')
	units := pstr.UnitsOf(s)
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u < 0xDC00 {
			if i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
				r := utf16.DecodeRune(rune(u), rune(units[i+1]))
				i++
				pushCharTo(out, r)
				continue
			}
			writeHexEscape(out, u)
			continue
		}
		if u >= 0xDC00 && u < 0xE000 {
			writeHexEscape(out, u)
			continue
		}
		switch u {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		case 0x08:
			out.WriteString("\\b")
		case 0x0c:
			out.WriteString("\\f")
		default:
			if u < 0x20 {
				writeHexEscape(out, u)
			} else {
				pushCharTo(out, rune(u))
			}
		}
	}
	out.WriteByte('"')
}
