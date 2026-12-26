// Package console is the console object of the live VM, ported from
// psychoscript's builtins::object console functions and convert::format_value.
package console

import (
	"strconv"
	"strings"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/date"
	"github.com/aperturerobotics/isojs/vm"
)

// maxStringLen is psychoscript's MAX_STRING_LEN in UTF-16 units: console
// text longer than this is refused with a RangeError.
const maxStringLen = 1 << 24

// maxDepth is psychoscript's MAX_CONSOLE_DEPTH: an object nested deeper than
// this shows as "...".
const maxDepth = 32

// FormatBounded is Format refused with psychoscript's RangeError when the text
// passes the string limit.
func FormatBounded(m *vm.VM, v vm.Value) (string, error) {
	text := Format(m, v)
	if tooLong(text) {
		return "", m.ThrowRangeError("Invalid string length")
	}
	return text, nil
}

// tooLong reports whether text is longer than maxStringLen UTF-16 units.
func tooLong(text string) bool {
	return len(text) > maxStringLen && vm.UnitLen(text) > maxStringLen
}

// Format is one value as console.log shows it, without running program code:
// a string or undefined at the top level as itself, anything else as
// psychoscript's format_inner writes it. Past three bytes per unit of the
// string limit the rest is left out, for FormatBounded to refuse.
func Format(m *vm.VM, v vm.Value) string {
	switch v.Kind {
	case vm.KindUndef, vm.KindUninit:
		return "undefined"
	case vm.KindNull:
		return "null"
	case vm.KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case vm.KindNum:
		return vm.NumToString(v.Num)
	case vm.KindStr:
		return m.Text(v.Str())
	case vm.KindSym:
		return m.SymbolText(v)
	}
	f := formatter{m: m}
	f.value(v)
	return f.out.String()
}

// formatter writes one console text; seen holds the objects being shown, so
// a revisit shows as [Circular] and its length is the nesting depth.
type formatter struct {
	m    *vm.VM
	out  strings.Builder
	seen []vm.ID
}

// value writes v nested inside another value: strings quoted.
func (f *formatter) value(v vm.Value) {
	// Stop once the text is past any length FormatBounded accepts.
	if f.out.Len() > 3*maxStringLen {
		return
	}
	m := f.m
	switch v.Kind {
	case vm.KindUndef:
		f.out.WriteString("undefined")
	case vm.KindUninit, vm.KindNull:
		f.out.WriteString("null")
	case vm.KindStr:
		f.out.WriteString(vm.QuoteString(m.Text(v.Str())))
	case vm.KindNum:
		f.out.WriteString(vm.NumToString(v.Num))
	case vm.KindBool:
		f.out.WriteString(strconv.FormatBool(v.Bool))
	case vm.KindSym:
		f.out.WriteString(m.SymbolText(v))
	case vm.KindBigInt:
		f.out.WriteString(m.BigOf(v).String())
		f.out.WriteByte('n')
	case vm.KindObj:
		f.object(v.Obj())
	}
}

// object writes object id, guarded by depth and circularity.
func (f *formatter) object(id vm.ID) {
	// Refuse a nest too deep, or an object already being shown.
	if len(f.seen) > maxDepth {
		f.out.WriteString("...")
		return
	}
	for _, s := range f.seen {
		if s == id {
			f.out.WriteString("[Circular]")
			return
		}
	}
	f.seen = append(f.seen, id)
	defer func() { f.seen = f.seen[:len(f.seen)-1] }()

	// Show it by kind.
	m := f.m
	obj := m.Obj(id)
	if in, ok := obj.Data().(vm.Inspected); ok {
		f.out.WriteString(in.JSInspect(m))
		return
	}
	switch obj.Kind {
	case vm.ObjArray:
		f.array(id)
	case vm.ObjClosure:
		if c := obj.Closure(); c != nil && c.Proto != nil && c.Proto.IsCtor {
			f.out.WriteString(classShown(m, id))
		} else {
			f.out.WriteString("[opaque reference]")
		}
	case vm.ObjOrdinary, vm.ObjArguments:
		f.record(id)
	case vm.ObjError:
		f.out.WriteString(errorText(m, id))
	case vm.ObjWrapper:
		prim := m.Unwrap(vm.ObjVal(id))
		f.out.WriteString("[" + m.TagOf(prim) + ": ")
		f.value(prim)
		f.out.WriteByte(']')
	case vm.ObjMap, vm.ObjSet:
		f.table(id, obj.Kind == vm.ObjSet)
	case vm.ObjPromise:
		f.out.WriteString("[Promise (await it to get its value)]")
	case vm.ObjDate:
		f.out.WriteString(date.Display(m.DateOf(vm.ObjVal(id)).Time))
	case vm.ObjBytes:
		f.out.WriteString(jsbytes.Inspect(m, id))
	case vm.ObjWeakMap:
		f.out.WriteString("WeakMap { <items unknown> }")
	case vm.ObjWeakSet:
		f.out.WriteString("WeakSet { <items unknown> }")
	case vm.ObjWeakRef:
		f.out.WriteString("WeakRef { <target unknown> }")
	case vm.ObjFinalization:
		f.out.WriteString("FinalizationRegistry { <items unknown> }")
	default:
		f.out.WriteString("[opaque reference]")
	}
}

// array writes an array as [a,b], a hole as nothing. A sparse array shows
// its dense items, then ",…" for the rest.
func (f *formatter) array(id vm.ID) {
	// Write each item in turn between the brackets.
	items := f.m.Obj(id).Items
	f.out.WriteByte('[')
	for i := range items {
		if i > 0 {
			f.out.WriteByte(',')
		}
		// Read the slot again: showing an earlier item runs no code, but
		// the slice is the array's own.
		if item := f.m.Obj(id).Items[i]; item.Kind != vm.KindUninit {
			f.value(item)
		}
	}
	if f.m.IsSparse(id) {
		f.out.WriteString(",…")
	}
	f.out.WriteByte(']')
}

// record writes an ordinary object or arguments object as {"k":v}, after
// its class's name when a class made it.
func (f *formatter) record(id vm.ID) {
	// Name the class first, then list the entries.
	m := f.m
	if name := instanceClassName(m, id); name != "" {
		f.out.WriteString(name)
		f.out.WriteByte(' ')
	}
	f.out.WriteByte('{')
	for i, e := range shownEntries(m, id) {
		if i > 0 {
			f.out.WriteByte(',')
		}
		f.out.WriteString(vm.QuoteString(m.Atoms.Text(e.key)))
		f.out.WriteByte(':')
		if e.label != "" {
			f.out.WriteString(e.label)
		} else {
			f.value(e.val)
		}
	}
	f.out.WriteByte('}')
}

// table writes a Map as Map(n) [[k,v]] or a Set as Set(n) [v].
func (f *formatter) table(id vm.ID, isSet bool) {
	// Head with the kind and size, then list the live entries.
	entries := f.m.Obj(id).Table().LiveEntries()
	name := "Map"
	if isSet {
		name = "Set"
	}
	f.out.WriteString(name + "(" + strconv.Itoa(len(entries)) + ") [")
	for i, e := range entries {
		if i > 0 {
			f.out.WriteByte(',')
		}
		if isSet {
			f.value(e.Key)
			continue
		}
		f.out.WriteByte('[')
		f.value(e.Key)
		f.out.WriteByte(',')
		f.value(e.Val)
		f.out.WriteByte(']')
	}
	f.out.WriteByte(']')
}

// entry is one shown property: its value, or for a program accessor the
// label that stands in for it.
type entry struct {
	key   vm.Atom
	val   vm.Value
	label string
}

// shownEntries is id's own enumerable string entries for display, as
// psychoscript's shown_entries gives them: a program accessor as its label,
// so showing a value never runs program code.
func shownEntries(m *vm.VM, id vm.ID) []entry {
	keys := m.OwnKeys(id)
	out := make([]entry, 0, len(keys))
	for _, k := range keys {
		if p, ok := m.Obj(id).Props.Get(k); ok && isProgramAccessor(m, p) {
			out = append(out, entry{key: k, label: accessorLabel(m, p)})
			continue
		}
		out = append(out, entry{key: k, val: peek(m, id, k)})
	}
	return out
}

// shownProperty is key read on id's chain for display: a program accessor
// found first gives its label.
func shownProperty(m *vm.VM, id vm.ID, key vm.Atom) (vm.Value, string) {
	for cur := id; cur != vm.NoID; cur = m.Obj(cur).Proto {
		if p, ok := m.Obj(cur).Props.Get(key); ok {
			if isProgramAccessor(m, p) {
				return vm.Undef(), accessorLabel(m, p)
			}
			break
		}
		if m.HasOwn(cur, key) {
			break
		}
	}
	return peek(m, id, key), ""
}

// isProgramAccessor reports whether p is an accessor with a half the
// program wrote, which display must not call.
func isProgramAccessor(m *vm.VM, p *vm.Prop) bool {
	return p.IsAccessor() && (programHalf(m, m.Heap.Getter(p)) || programHalf(m, m.Heap.Setter(p)))
}

// programHalf reports whether an accessor half is a program function.
func programHalf(m *vm.VM, h *vm.Value) bool {
	if h == nil || h.Kind != vm.KindObj {
		return false
	}
	k := m.Obj(h.Obj()).Kind
	return k == vm.ObjClosure || k == vm.ObjBound
}

// accessorLabel is how display shows a program accessor, in Node's words.
func accessorLabel(m *vm.VM, p *vm.Prop) string {
	// A half holding undefined counts as absent.
	g, s := m.Heap.Getter(p), m.Heap.Setter(p)
	hasGet := g != nil && g.Kind != vm.KindUndef
	hasSet := s != nil && s.Kind != vm.KindUndef
	switch {
	case !hasGet:
		return "[Setter]"
	case !hasSet:
		return "[Getter]"
	}
	return "[Getter/Setter]"
}

// peek reads key on id's chain without running program code: a program
// accessor reads as undefined.
func peek(m *vm.VM, id vm.ID, key vm.Atom) vm.Value {
	for cur := id; cur != vm.NoID; cur = m.Obj(cur).Proto {
		if p, ok := m.Obj(cur).Props.Get(key); ok {
			if isProgramAccessor(m, p) {
				return vm.Undef()
			}
			break
		}
		if m.HasOwn(cur, key) {
			break
		}
	}
	return m.GetObj(id, key)
}

// ownName is the string in object id's own name property, or "".
func ownName(m *vm.VM, id vm.ID) string {
	if !m.HasOwn(id, m.Names.Name) {
		return ""
	}
	if p, ok := m.Obj(id).Props.Get(m.Names.Name); ok && p.IsAccessor() {
		return ""
	}
	if n := m.GetObj(id, m.Names.Name); n.Kind == vm.KindStr {
		return m.Text(n.Str())
	}
	return ""
}

// classShown is how console shows a class: [class A] or
// [class B extends A].
func classShown(m *vm.VM, id vm.ID) string {
	// Name the class, and its parent when it extends a function.
	name := ownName(m, id)
	if name == "" {
		name = "(anonymous)"
	}
	parent := ""
	if p := m.Obj(id).Proto; p != vm.NoID && m.Obj(id).Closure().Proto.IsDerived && m.IsCallable(vm.ObjVal(p)) {
		parent = ownName(m, p)
	}
	if parent == "" {
		return "[class " + name + "]"
	}
	return "[class " + name + " extends " + parent + "]"
}

// instanceClassName is the name of the class that made id, from its
// prototype's own constructor data property, or "" when no class made it.
func instanceClassName(m *vm.VM, id vm.ID) string {
	// Only a class constructor on the prototype names the instance.
	proto := m.Obj(id).Proto
	if proto == vm.NoID {
		return ""
	}
	p, ok := m.Obj(proto).Props.Get(m.Names.Constructor)
	if !ok || p.IsAccessor() || p.Value.Kind != vm.KindObj {
		return ""
	}
	ctor := m.Obj(p.Value.Obj())
	if ctor.Kind != vm.ObjClosure || ctor.Closure() == nil || ctor.Closure().Proto == nil || !ctor.Closure().Proto.IsCtor {
		return ""
	}
	return ownName(m, p.Value.Obj())
}

// errorText is an error as Error.prototype.toString makes it, from its name
// and message read without running program code.
func errorText(m *vm.VM, id vm.ID) string {
	// Read the parts quietly, then join them as toString does.
	name := "Error"
	if v := peek(m, id, m.Names.Name); v.Kind != vm.KindUndef {
		name = quietString(m, v)
	}
	msg := ""
	if v := peek(m, id, m.Names.Message); v.Kind != vm.KindUndef {
		msg = quietString(m, v)
	}
	switch {
	case msg == "":
		return name
	case name == "":
		return msg
	}
	return name + ": " + msg
}

// quietString is a primitive's text, or "" for a symbol or an object, whose
// conversion would run program code or throw.
func quietString(m *vm.VM, v vm.Value) string {
	if v.Kind == vm.KindObj || v.Kind == vm.KindSym {
		return ""
	}
	s, err := m.ToString(v)
	if err != nil {
		return ""
	}
	return s
}
