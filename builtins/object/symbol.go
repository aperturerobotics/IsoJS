package object

import (
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// symbol.go installs Symbol and Symbol.prototype on the live VM, ported from
// psychoscript's builtins/object.rs (symbol_ctor, setup_symbols). The four
// well-known symbols are the only symbols: Symbol is neither callable nor a
// constructor, and exists to hold them.

// wellKnown lists Symbol's constants in psychoscript's definition order.
var wellKnown = []struct {
	// name is the static property's name.
	name string
	// key is the symbol's reserved atom.
	key jsvm.Atom
}{
	{"asyncIterator", jsvm.SymAsyncIterator},
	{"iterator", jsvm.SymIterator},
	{"toPrimitive", jsvm.SymToPrimitive},
	{"toStringTag", jsvm.SymToStringTag},
}

// InstallSymbol defines the Symbol global, its constants and the methods of
// Symbol.prototype.
func InstallSymbol(v *jsvm.Vm) {
	// Symbol may not be passed as a callback, and its constants are fixed.
	sp := v.Realm.SymbolProto
	ctor := v.Ctor("Symbol", 0, liveSymbolCtor, sp, jsvm.UndefValue())
	v.Heap.Get(ctor.Obj()).Flags &^= jsvm.FlagConstructor
	v.Heap.Get(ctor.Obj()).Flags |= jsvm.FlagNotCallback
	for _, w := range wellKnown {
		v.DefineConst(ctor.Obj(), v.Atoms.Intern(w.name), jsvm.SymValue(uint32(w.key)))
	}

	// The prototype converts a symbol to its text or itself and is tagged
	// "Symbol"; its Symbol.toPrimitive is read-only but configurable.
	v.Method(sp, "toString", 0, liveSymbolToString)
	v.Method(sp, "valueOf", 0, liveSymbolValueOf)
	v.DefineGetter(sp, v.Atoms.Intern("description"), v.NativeFunction("get description", 0, liveSymbolDescription, jsvm.UndefValue()))
	toPrim := v.NativeFunction("[Symbol.toPrimitive]", 1, liveSymbolToPrimitive, jsvm.UndefValue())
	_ = v.DefineOwnProperty(sp, jsvm.SymToPrimitive, jsvm.Descriptor{
		Value: toPrim, HasValue: true,
		HasWritable: true, HasEnumerable: true,
		Configurable: true, HasConfigurable: true,
	})

	// The tag is read only and configurable, as psychoscript defines it.
	_ = v.DefineOwnProperty(sp, jsvm.SymToStringTag, jsvm.Descriptor{
		Value: v.StrVal("Symbol"), HasValue: true,
		HasWritable: true, HasEnumerable: true,
		Configurable: true, HasConfigurable: true,
	})
}

// liveSymbolCtor is Symbol(...), which throws, since only the well-known
// symbols exist. Symbol is no constructor, so new Symbol fails as new of any
// native does.
func liveSymbolCtor(v *jsvm.Vm, _ jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return jsvm.UndefValue(), v.ThrowTypeError("Symbol is not callable; only Symbol.asyncIterator, Symbol.iterator, " +
		"Symbol.toPrimitive and Symbol.toStringTag are available.")
}

// liveThisSymbol returns the symbol a Symbol.prototype method named name was
// called on, or psychoscript's TypeError for any other receiver.
func liveThisSymbol(v *jsvm.Vm, this jsvm.Value, name string) (jsvm.Value, error) {
	this = v.Unwrap(this)
	if this.Kind != jsvm.KindSym {
		return jsvm.UndefValue(), v.ThrowTypeError("Symbol.prototype." + name + " requires that 'this' be a Symbol.")
	}
	return this, nil
}

// liveSymbolToString is Symbol.prototype.toString: "Symbol(<description>)".
func liveSymbolToString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	s, err := liveThisSymbol(v, this, "toString")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return v.StrVal(v.SymbolText(s)), nil
}

// liveSymbolValueOf is Symbol.prototype.valueOf.
func liveSymbolValueOf(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return liveThisSymbol(v, this, "valueOf")
}

// liveSymbolToPrimitive is Symbol.prototype[Symbol.toPrimitive].
func liveSymbolToPrimitive(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return liveThisSymbol(v, this, "[Symbol.toPrimitive]")
}

// liveSymbolDescription is the Symbol.prototype.description getter: the
// symbol's name, "Symbol.iterator" for Symbol.iterator.
func liveSymbolDescription(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	s, err := liveThisSymbol(v, this, "description")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return v.StrVal(v.Atoms.Text(jsvm.Atom(s.Sym()))), nil
}
