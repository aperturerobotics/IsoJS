package convert

import (
	"fmt"
	"slices"
	stdstrings "strings"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

// TextTooLong reports whether text exceeds the runtime UTF-16 string limit.
func TextTooLong(text string) bool {
	// Check byte length first to skip rune scanning for short strings.
	if len(text) <= rt.MaxStringLen {
		return false
	}
	units := 0
	for _, r := range text {
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		if units > rt.MaxStringLen {
			return true
		}
	}
	return false
}

// FormatValueBounded formats v for console display, failing with a RangeError
// if the formatted string exceeds the string length limit.
func FormatValueBounded(vm *rt.VM, v rt.Value) (string, *rt.Value) {
	// Format first, then verify the UTF-16 length limit.
	text := FormatValue(vm, v)
	if TextTooLong(text) {
		err := vm.RangeError("Invalid string length")
		return "", &err
	}
	return text, nil
}

// FormatValue formats a single value for console display without running user
// code. Output stops once it passes 3 * MaxStringLen bytes so FormatValueBounded
// can reject oversized values.
func FormatValue(vm *rt.VM, v rt.Value) string {
	// Handle top-level undefined and strings directly without extra quoting.
	switch v.Tag {
	case rt.ValUndef, rt.ValUninit:
		return "undefined"
	case rt.ValStr:
		return vm.Text(v.ID)
	default:
		var out stdstrings.Builder
		var seen []rt.ID
		formatInner(vm, &out, v, &seen)
		return out.String()
	}
}

func formatInner(vm *rt.VM, out *stdstrings.Builder, v rt.Value, seen *[]rt.ID) {
	// Guard against runaway output before formatting the current node.
	if out.Len() > 3*rt.MaxStringLen {
		return
	}
	switch v.Tag {
	case rt.ValUndef:
		out.WriteString("undefined")
	case rt.ValUninit, rt.ValNull:
		out.WriteString("null")
	case rt.ValStr:
		quoteStr(vm, out, v.ID)
	case rt.ValNum:
		pstr.WriteNum(out, v.Num)
	case rt.ValBool:
		if v.B {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case rt.ValSym:
		out.WriteString(rt.SymbolText(pstr.Atom(v.ID)))
	case rt.ValBig:
		out.WriteString(vm.BigText(v.ID))
		out.WriteByte('n')
	case rt.ValObj:
		formatObj(vm, out, v.ID, seen)
	}
}

func formatObj(vm *rt.VM, out *stdstrings.Builder, id rt.ID, seen *[]rt.ID) {
	// Enforce console depth and circularity guards before recursing.
	if len(*seen) > maxConsoleDepth {
		out.WriteString("...")
		return
	}
	if slices.Contains(*seen, id) {
		out.WriteString("[Circular]")
		return
	}
	*seen = append(*seen, id)
	defer func() { *seen = (*seen)[:len(*seen)-1] }()

	// Format the object by its kind, starting with array items and the sparse
	// marker.
	o := &vm.Heap[id]
	switch o.Kind {
	case rt.KindArray:
		out.WriteByte('[')
		for i, item := range o.Items {
			if i > 0 {
				out.WriteByte(',')
			}
			if item.Tag != rt.ValUninit {
				formatInner(vm, out, item, seen)
			}
		}
		if o.Flags&rt.FlagSparse != 0 {
			out.WriteString(",\u2026")
		}
		out.WriteByte(']')

	case rt.KindOrdinary, rt.KindHostItems, rt.KindArguments:
		if o.ClassName != "" {
			out.WriteString(o.ClassName)
			out.WriteByte(' ')
		}
		out.WriteByte('{')
		for i, entry := range vm.ShownEntries(id) {
			if i > 0 {
				out.WriteByte(',')
			}
			quoteStr(vm, out, vm.Atoms.AtomStr(entry.Key))
			out.WriteByte(':')
			if entry.IsAccessor {
				out.WriteString(entry.Label)
			} else {
				formatInner(vm, out, entry.Value, seen)
			}
		}
		out.WriteByte('}')

	case rt.KindError:
		out.WriteString(ErrorToString(vm, id))

	case rt.KindMap, rt.KindSet:
		isSet := o.Kind == rt.KindSet
		entries := append([]rt.MapEntry(nil), o.Entries...)
		kindName := "Map"
		if isSet {
			kindName = "Set"
		}
		fmt.Fprintf(out, "%s(%d) [", kindName, len(entries))
		for i, e := range entries {
			if i > 0 {
				out.WriteByte(',')
			}
			if isSet {
				formatInner(vm, out, e.Key, seen)
			} else {
				out.WriteByte('[')
				formatInner(vm, out, e.Key, seen)
				out.WriteByte(',')
				formatInner(vm, out, e.Value, seen)
				out.WriteByte(']')
			}
		}
		out.WriteByte(']')

	case rt.KindPromise:
		out.WriteString("[Promise (await it to get its value)]")

	default:
		if o.Inspect != "" {
			out.WriteString(o.Inspect)
		} else {
			out.WriteString("[opaque reference]")
		}
	}
}
