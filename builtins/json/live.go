// Package json is JSON.parse and JSON.stringify on the live vm, ported from
// psychoscript's builtins/object.rs (json_parse, json_stringify) and
// convert.rs.
package json

import (
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// maxIndent is the most units of indent JSON.stringify uses per level.
const maxIndent = 10

// Install defines the JSON namespace with parse and stringify.
func Install(v *jsvm.Vm) {
	// The namespace is recorded in the realm so describe can name it.
	id := v.NewObject()
	v.Realm.JSONObj = id
	v.Method(id, "parse", 2, liveParse)
	v.Method(id, "stringify", 3, liveStringify)
	v.Global("JSON", jsvm.ObjValue(id))
}

// liveParse is JSON.parse(text, reviver).
func liveParse(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// A plain object or array was parsed already and is returned unchanged.
	arg := jsvm.Arg(args, 0)
	if arg.Kind == jsvm.KindObj {
		if obj := v.Heap.Get(arg.Obj); obj.Kind == jsvm.ObjArray || (obj.Kind == jsvm.ObjOrdinary && obj.Data() == nil) {
			return arg, nil
		}
	}
	text, err := v.ToString(arg)
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// Without a reviver the parse is the result.
	f := jsvm.Arg(args, 1)
	if !v.IsCallable(f) {
		val, _, err := parseText(v, text, false)
		return val, err
	}

	// A reviver walks the result from a holder {"": value}.
	val, snap, err := parseText(v, text, true)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if err := v.RequireCallback(f, "JSON.parse"); err != nil {
		return jsvm.UndefValue(), err
	}
	holder := v.NewObject()
	v.Define(holder, v.Atoms.Intern(""), val)
	r := &reviver{v: v, f: f, source: v.Atoms.Intern("source")}
	return r.revive(jsvm.ObjValue(holder), v.StrVal(""), snap, 0)
}

// liveStringify is JSON.stringify(value, replacer, space).
func liveStringify(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// A replacer is a function or an array listing the keys to keep.
	opts := &options{replacer: jsvm.UndefValue()}
	replacer := jsvm.Arg(args, 1)
	switch {
	case v.IsCallable(replacer):
		if err := v.RequireCallback(replacer, "JSON.stringify"); err != nil {
			return jsvm.UndefValue(), err
		}
		opts.replacer = replacer
	case replacer.Kind == jsvm.KindObj && v.Heap.Get(replacer.Obj).Kind == jsvm.ObjArray:
		allow, err := allowList(v, replacer.Obj)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		opts.allow = allow
	}

	// A number indents by that many spaces and a string by its first units.
	switch space := jsvm.Arg(args, 2); space.Kind {
	case jsvm.KindNum:
		n := 0
		if space.Num > 0 {
			n = int(min(space.Num, maxIndent))
		}
		opts.indent = spaces[:n]
	case jsvm.KindStr:
		units := jsvm.UnitsOf(v.Text(space.Str))
		opts.indent = jsvm.StringFromUnits(units[:min(len(units), maxIndent)])
	}
	return stringify(v, jsvm.Arg(args, 0), opts)
}

// spaces holds the most indent a number may ask for.
const spaces = "          "

// allowList reads a replacer array's string and number items as keys, each
// once, in array order.
func allowList(v *jsvm.Vm, id jsvm.Id) ([]jsvm.Atom, error) {
	// Holes and other kinds of items pick nothing; repeats keep the first.
	items := v.Heap.Get(id).Items
	allow := make([]jsvm.Atom, 0, len(items))
	seen := make(map[jsvm.Atom]struct{}, len(items))
	for _, it := range items {
		if it.Kind != jsvm.KindStr && it.Kind != jsvm.KindNum {
			continue
		}
		a, err := v.KeyOf(it)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[a]; !dup {
			seen[a] = struct{}{}
			allow = append(allow, a)
		}
	}
	return allow, nil
}
