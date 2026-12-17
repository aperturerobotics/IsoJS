package object

import (
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// This file ports psychoscript's Error built-ins (builtins/object.rs: the
// error setup, make_error_from, error_ctor, aggregate_error_ctor,
// error_is_error and error_to_string) to the live vm. Each constructor's data
// value is its prototype, so prototype.constructor links back to it and every
// non-Error constructor inherits from Error.

// errorType is one error constructor and the prototype its instances get.
type errorType struct {
	// name is the constructor's global name.
	name string
	// proto is the prototype instances inherit from.
	proto jsvm.Id
}

// InstallErrors defines the Error constructors, Error.isError and
// Error.prototype.toString.
func InstallErrors(v *jsvm.Vm) {
	// EvalError has no realm prototype of its own, so it gets a fresh one.
	r := &v.Realm
	evalProto := v.Plain(r.ErrorProto)
	v.DefineHidden(evalProto, v.Names.Name, v.StaticStr("EvalError"))
	v.DefineHidden(evalProto, v.Names.Message, v.StaticStr(""))
	types := []errorType{
		{"Error", r.ErrorProto},
		{"TypeError", r.TypeErrorProto},
		{"RangeError", r.RangeErrorProto},
		{"SyntaxError", r.SyntaxErrorProto},
		{"ReferenceError", r.ReferenceErrorProto},
		{"AggregateError", r.AggregateErrorProto},
		{"EvalError", evalProto},
		{"URIError", r.URIErrorProto},
	}

	// Error comes first so the others can inherit from it.
	var errorCtor jsvm.Id
	for _, t := range types {
		fn := liveErrorCtor
		if t.name == "AggregateError" {
			fn = liveAggregateErrorCtor
		}
		c := v.Ctor(t.name, 1, fn, t.proto, jsvm.ObjValue(t.proto))
		if t.name == "Error" {
			errorCtor = c.Obj()
			v.Method(c.Obj(), "isError", 1, liveIsError)
			continue
		}
		v.Heap.Get(c.Obj()).Proto = errorCtor
	}
	v.Method(r.ErrorProto, "toString", 0, liveErrorToString)
}

// errorProto returns the prototype a constructed error gets: the one its
// constructor was created with.
func errorProto(v *jsvm.Vm, callee jsvm.Id, fallback jsvm.Id) jsvm.Id {
	if d := v.CalleeData(callee); d.Kind == jsvm.KindObj {
		return d.Obj()
	}
	return fallback
}

// makeError creates an error over proto from a constructor's message and
// options arguments, copying options.cause when options has that key.
func makeError(v *jsvm.Vm, proto jsvm.Id, message, options jsvm.Value) (jsvm.Value, error) {
	// An undefined message leaves the prototype's empty message in place.
	msg, hasMsg := "", message.Kind != jsvm.KindUndef
	if hasMsg {
		s, err := v.ToString(message)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		msg = s
	}
	id := v.NewErrorObject(proto, msg, hasMsg)

	// The cause is copied only when the options object has it, even inherited.
	if options.Kind == jsvm.KindObj && v.HasProperty(options.Obj(), v.Names.Cause) {
		c, err := v.Get(options.Obj(), v.Names.Cause)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		v.DefineHidden(id, v.Names.Cause, c)
	}
	return jsvm.ObjValue(id), nil
}

// liveErrorCtor is Error(message, options) and each native error type.
func liveErrorCtor(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
	proto := errorProto(v, callee, v.Realm.ErrorProto)
	return makeError(v, proto, jsvm.Arg(args, 0), jsvm.Arg(args, 1))
}

// liveAggregateErrorCtor is AggregateError(errors, message, options): the
// error gets a hidden errors array read from the iterable.
func liveAggregateErrorCtor(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
	// Build the error first, then read the errors from the iterable.
	proto := errorProto(v, callee, v.Realm.AggregateErrorProto)
	e, err := makeError(v, proto, jsvm.Arg(args, 1), jsvm.Arg(args, 2))
	if err != nil {
		return jsvm.UndefValue(), err
	}
	list, err := v.CollectIterable(jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefValue(), err
	}
	v.DefineHidden(e.Obj(), v.Names.Errors, v.NewArray(list))
	return e, nil
}

// liveIsError is Error.isError(value): whether value is an error object.
func liveIsError(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	x := jsvm.Arg(args, 0)
	return jsvm.BoolValue(x.Kind == jsvm.KindObj && v.Heap.Get(x.Obj()).Kind == jsvm.ObjError), nil
}

// liveErrorToString is Error.prototype.toString: "name: message", leaving
// out whichever part is empty.
func liveErrorToString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// The receiver must be an object; name and message are read through getters.
	if this.Kind != jsvm.KindObj {
		return jsvm.UndefValue(), v.ThrowTypeError("Error.prototype.toString called on a non-object")
	}
	name, err := errorPart(v, this.Obj(), v.Names.Name, "Error")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	msg, err := errorPart(v, this.Obj(), v.Names.Message, "")
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// Join the parts, dropping an empty one.
	switch {
	case msg == "":
		return v.StrVal(name), nil
	case name == "":
		return v.StrVal(msg), nil
	}
	return v.StrVal(name + ": " + msg), nil
}

// errorPart reads property key of error id as a string, or def when
// undefined; a program getter fails inside an operator's inline conversion.
func errorPart(v *jsvm.Vm, id jsvm.Id, key jsvm.Atom, def string) (string, error) {
	val, err := v.ConvertRead(id, key)
	if err != nil || val.Kind == jsvm.KindUndef {
		return def, err
	}
	return v.ToString(val)
}
