package object

import (
	"encoding/json"
	"io"
	"math"
	"strconv"
	"strings"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func jsonParse(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Parse JSON text into VM values while preserving object property insertion order.
	s, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	dec := json.NewDecoder(strings.NewReader(s))
	val, err := decodeJSONValue(vm, dec)
	if err != nil {
		return runtime.UndefValue(), vm.SyntaxError("JSON.parse: " + err.Error())
	}
	if _, trailing := dec.Token(); trailing != io.EOF {
		return runtime.UndefValue(), vm.SyntaxError("JSON.parse: unexpected trailing data")
	}

	// Apply optional reviver callback bottom-up from a root holder object.
	reviver := runtime.Arg(args, 1)
	if isCallableVal(vm, reviver) {
		root := vm.NewPlainObject()
		vm.Obj(root).SetOwn("", val, runtime.PropDefault)
		return reviveJSON(vm, reviver, root, "")
	}
	return val, nil
}

func decodeJSONValue(vm *runtime.VM, dec *json.Decoder) (runtime.Value, error) {
	// Decode the next JSON token recursively into a VM Value.
	tok, err := dec.Token()
	if err != nil {
		return runtime.UndefValue(), err
	}
	return decodeJSONToken(vm, dec, tok)
}

func decodeJSONToken(vm *runtime.VM, dec *json.Decoder, tok json.Token) (runtime.Value, error) {
	switch x := tok.(type) {
	case nil:
		return runtime.NullValue(), nil
	case bool:
		return runtime.BoolValue(x), nil
	case float64:
		return runtime.NumValue(x), nil
	case string:
		return runtime.StrValue(x), nil
	case json.Delim:
		if x == '[' {
			return decodeJSONArray(vm, dec)
		}
		if x == '{' {
			return decodeJSONObject(vm, dec)
		}
	}
	return runtime.UndefValue(), io.ErrUnexpectedEOF
}

func decodeJSONArray(vm *runtime.VM, dec *json.Decoder) (runtime.Value, error) {
	// Collect array elements until the closing ']'.
	items := make([]runtime.Value, 0)
	for dec.More() {
		item, err := decodeJSONValue(vm, dec)
		if err != nil {
			return runtime.UndefValue(), err
		}
		items = append(items, item)
	}
	if _, err := dec.Token(); err != nil {
		return runtime.UndefValue(), err
	}
	return vm.NewArray(items), nil
}

func decodeJSONObject(vm *runtime.VM, dec *json.Decoder) (runtime.Value, error) {
	// Populate plain object properties in the exact order they appear in the JSON text.
	id := vm.NewPlainObject()
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return runtime.UndefValue(), err
		}
		key, ok := kTok.(string)
		if !ok {
			return runtime.UndefValue(), io.ErrUnexpectedEOF
		}
		val, err := decodeJSONValue(vm, dec)
		if err != nil {
			return runtime.UndefValue(), err
		}
		vm.Obj(id).SetOwn(key, val, runtime.PropDefault)
	}
	if _, err := dec.Token(); err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.ObjValue(id), nil
}

func reviveJSON(vm *runtime.VM, reviver runtime.Value, holder runtime.Id, name string) (runtime.Value, error) {
	// Walk child properties before invoking reviver(name, val) on holder.
	val, err := vm.GetProp(holder, name)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if val.IsObj() {
		if err := reviveChildren(vm, reviver, val.Obj); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return vm.Call(reviver, runtime.ObjValue(holder), []runtime.Value{runtime.StrValue(name), val})
}

func reviveChildren(vm *runtime.VM, reviver runtime.Value, objID runtime.Id) error {
	// Revive array elements or own enumerable object properties in order.
	o := vm.Obj(objID)
	if o.Kind == runtime.ObjArray {
		for i := 0; i < len(o.ArrayItems); i++ {
			k := strconv.Itoa(i)
			nv, err := reviveJSON(vm, reviver, objID, k)
			if err != nil {
				return err
			}
			if nv.IsUndef() {
				o.ArrayItems[i] = runtime.UndefValue()
			} else {
				o.ArrayItems[i] = nv
			}
		}
		return nil
	}
	keys := make([]string, 0, len(o.Props))
	for _, p := range o.Props {
		if p.Flags&runtime.PropEnumerable != 0 {
			keys = append(keys, p.Key)
		}
	}
	for _, k := range keys {
		nv, err := reviveJSON(vm, reviver, objID, k)
		if err != nil {
			return err
		}
		if nv.IsUndef() {
			o.DeleteOwn(k)
		} else {
			o.SetOwn(k, nv, runtime.PropDefault)
		}
	}
	return nil
}

type jsonState struct {
	vm       *runtime.VM
	replFn   runtime.Value
	hasFn    bool
	allow    []string
	hasAllow bool
	gap      string
	seen     map[runtime.Id]bool
	buf      strings.Builder
}

func jsonStringify(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Parse optional replacer (function or property allowlist) and indentation space.
	st := &jsonState{vm: vm, seen: make(map[runtime.Id]bool)}
	repl := runtime.Arg(args, 1)
	if isCallableVal(vm, repl) {
		st.replFn = repl
		st.hasFn = true
	} else if repl.IsObj() && vm.Obj(repl.Obj).Kind == runtime.ObjArray {
		st.hasAllow = true
		seenKey := make(map[string]bool)
		for _, item := range vm.Obj(repl.Obj).ArrayItems {
			var k string
			switch item.Kind {
			case runtime.KindStr:
				k = item.Str
			case runtime.KindNum:
				k = runtime.FormatNumber(item.Num)
			default:
				continue
			}
			if !seenKey[k] {
				seenKey[k] = true
				st.allow = append(st.allow, k)
			}
		}
	}
	st.gap = jsonSpaceGap(runtime.Arg(args, 2))

	// Serialize the root value via a synthetic {"": value} wrapper.
	wrapper := vm.NewPlainObject()
	vm.Obj(wrapper).SetOwn("", runtime.Arg(args, 0), runtime.PropDefault)
	ok, err := st.serializeProp(wrapper, "", "")
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !ok {
		return runtime.UndefValue(), nil
	}
	return runtime.StrValue(st.buf.String()), nil
}

func jsonSpaceGap(space runtime.Value) string {
	// Clamp numeric space to 0..10 ASCII spaces or truncate string space to 10 runes.
	switch space.Kind {
	case runtime.KindNum:
		// Clamp in float64 so an infinite or huge space is never converted to int.
		n := runtime.ToInteger(space.Num)
		if n <= 0 {
			return ""
		}
		return strings.Repeat(" ", int(min(n, 10)))
	case runtime.KindStr:
		if len(space.Str) == 0 {
			return ""
		}
		r := []rune(space.Str)
		if len(r) > 10 {
			r = r[:10]
		}
		return string(r)
	default:
		return ""
	}
}

func (st *jsonState) serializeProp(holder runtime.Id, key, indent string) (bool, error) {
	// Read property, apply toJSON and replacer, then emit the JSON representation.
	val, err := st.vm.GetProp(holder, key)
	if err != nil {
		return false, err
	}
	if val.IsObj() {
		toJSON, err := st.vm.GetProp(val.Obj, "toJSON")
		if err != nil {
			return false, err
		}
		if isCallableVal(st.vm, toJSON) {
			val, err = st.vm.Call(toJSON, val, []runtime.Value{runtime.StrValue(key)})
			if err != nil {
				return false, err
			}
		}
	}
	if st.hasFn {
		val, err = st.vm.Call(st.replFn, runtime.ObjValue(holder), []runtime.Value{runtime.StrValue(key), val})
		if err != nil {
			return false, err
		}
	}
	return st.emitValue(val, indent)
}

func (st *jsonState) emitValue(v runtime.Value, indent string) (bool, error) {
	// Emit primitive or structured JSON value, returning false for omitted values.
	switch v.Kind {
	case runtime.KindUndef, runtime.KindUninit, runtime.KindSym:
		return false, nil
	case runtime.KindNull:
		st.buf.WriteString("null")
		return true, nil
	case runtime.KindBool:
		if v.Bool {
			st.buf.WriteString("true")
		} else {
			st.buf.WriteString("false")
		}
		return true, nil
	case runtime.KindNum:
		if math.IsNaN(v.Num) || math.IsInf(v.Num, 0) {
			st.buf.WriteString("null")
		} else {
			st.buf.WriteString(runtime.FormatNumber(v.Num))
		}
		return true, nil
	case runtime.KindStr:
		writeJSONString(&st.buf, v.Str)
		return true, nil
	case runtime.KindBig:
		return false, st.vm.TypeError("Do not know how to serialize a BigInt")
	case runtime.KindObj:
		o := st.vm.Obj(v.Obj)
		if o.Kind == runtime.ObjFunction || o.Kind == runtime.ObjBound {
			return false, nil
		}
		if st.seen[v.Obj] {
			return false, st.vm.TypeError("Converting circular structure to JSON")
		}
		st.seen[v.Obj] = true
		defer delete(st.seen, v.Obj)
		if o.Kind == runtime.ObjArray {
			return true, st.emitArray(v.Obj, indent)
		}
		return true, st.emitObject(v.Obj, indent)
	default:
		return false, nil
	}
}

func (st *jsonState) emitArray(id runtime.Id, indent string) error {
	// Serialize array elements, turning omitted elements into "null".
	n := len(st.vm.Obj(id).ArrayItems)
	if n == 0 {
		st.buf.WriteString("[]")
		return nil
	}
	step := indent + st.gap
	st.buf.WriteByte('[')
	for i := 0; i < n; i++ {
		if i > 0 {
			st.buf.WriteByte(',')
		}
		if st.gap != "" {
			st.buf.WriteByte('\n')
			st.buf.WriteString(step)
		}
		ok, err := st.serializeProp(id, strconv.Itoa(i), step)
		if err != nil {
			return err
		}
		if !ok {
			st.buf.WriteString("null")
		}
	}
	if st.gap != "" {
		st.buf.WriteByte('\n')
		st.buf.WriteString(indent)
	}
	st.buf.WriteByte(']')
	return nil
}

func (st *jsonState) emitObject(id runtime.Id, indent string) error {
	// Serialize own enumerable keys (or allowlist keys) in insertion order.
	var keys []string
	if st.hasAllow {
		keys = st.allow
	} else {
		o := st.vm.Obj(id)
		keys = make([]string, 0, len(o.Props))
		for _, p := range o.Props {
			if p.Flags&runtime.PropEnumerable != 0 {
				keys = append(keys, p.Key)
			}
		}
	}

	// Buffer each emitted property so empty objects collapse to "{}".
	step := indent + st.gap
	saved := st.buf.String()
	st.buf.Reset()
	count := 0
	for _, k := range keys {
		mark := st.buf.Len()
		if count > 0 {
			st.buf.WriteByte(',')
		}
		if st.gap != "" {
			st.buf.WriteByte('\n')
			st.buf.WriteString(step)
		}
		writeJSONString(&st.buf, k)
		if st.gap != "" {
			st.buf.WriteString(": ")
		} else {
			st.buf.WriteByte(':')
		}
		ok, err := st.serializeProp(id, k, step)
		if err != nil {
			return err
		}
		if !ok {
			// Roll back the key prefix when the property value was omitted.
			prefix := st.buf.String()[:mark]
			st.buf.Reset()
			st.buf.WriteString(prefix)
			continue
		}
		count++
	}

	// Restore the outer buffer and wrap the collected properties in braces.
	body := st.buf.String()
	st.buf.Reset()
	st.buf.WriteString(saved)
	if count == 0 {
		st.buf.WriteString("{}")
		return nil
	}

	// Wrap the buffered body in braces, breaking the line when a gap is set.
	st.buf.WriteByte('{')
	st.buf.WriteString(body)
	if st.gap != "" {
		st.buf.WriteByte('\n')
		st.buf.WriteString(indent)
	}
	st.buf.WriteByte('}')
	return nil
}

func writeJSONString(b *strings.Builder, s string) {
	// Encode s as a JSON string without HTML-escaping '<', '>', or '&'.
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\b':
			b.WriteString("\\b")
		case '\f':
			b.WriteString("\\f")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			if r < 0x20 {
				b.WriteString("\\u00")
				const hex = "0123456789abcdef"
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&0xf])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

func isCallableVal(vm *runtime.VM, v runtime.Value) bool {
	if !v.IsObj() {
		return false
	}
	k := vm.Obj(v.Obj).Kind
	return k == runtime.ObjFunction || k == runtime.ObjBound
}
