package engine

import (
	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/vm"
)

// response.go makes a streaming response the program's object, as
// psychoscript 0.9.0's response_from_host does: its fields, a live bodyUsed,
// the reading methods, and a body with a live locked, cancel, getReader and
// async iteration. The live accessors' getters are host functions answering
// from the body's state; everything else the body does is a host call.

// responseFromHost copies streaming response r at label into the program.
func responseFromHost(b *HostBoundary, r *hostfunc.StreamingResponse, label string, depth int) (vm.Value, *thrown) {
	// Make the body's object, when the response has a body.
	v := b.v
	if r == nil {
		return vm.UndefValue(), nil
	}
	surface := r.Surface(label)
	body := vm.NullValue()
	if bs := surface.Body; bs != nil {
		id := v.NewObject()
		v.DefineGetter(id, v.Atoms.Intern("locked"), wrapHost(b, bs.Locked, label+".body.locked"))
		v.Define(id, v.Atoms.Intern("cancel"), wrapHost(b, bs.Cancel, label+".body.cancel"))
		v.Define(id, v.Atoms.Intern("getReader"), getReader(b, bs.Attach, label+".body.getReader()"))
		for _, p := range bs.Unsupported {
			key := p.Key.ToStringLossy()
			v.Define(id, v.Atoms.Intern(key), wrapHost(b, p.Value.FuncVal, label+".body."+key))
		}
		v.Define(id, vm.SymAsyncIterator, wrapHost(b, bs.Iterate, label+".body[Symbol.asyncIterator]"))
		body = vm.ObjValue(id)
	}

	// The fields, in the reference's order, then the body, bodyUsed and the
	// methods.
	result := v.NewObject()
	fields := []hostfunc.HostProperty{
		{Key: hostfunc.NewHostString("type"), Value: hostfunc.StringValue(r.ResponseType)},
		{Key: hostfunc.NewHostString("url"), Value: hostfunc.StringValue(r.URL)},
		{Key: hostfunc.NewHostString("status"), Value: hostfunc.NumberValue(float64(r.Status))},
		{Key: hostfunc.NewHostString("statusText"), Value: hostfunc.StringValue(r.StatusText)},
		{Key: hostfunc.NewHostString("ok"), Value: hostfunc.BoolValue(r.Ok())},
		{Key: hostfunc.NewHostString("headers"), Value: hostfunc.HostValue{Kind: hostfunc.HostHeaders, PairsVal: r.Headers}},
	}
	for i := range fields {
		key := fields[i].Key.ToStringLossy()
		val, err := fromHost(b, &fields[i].Value, label+"."+key, depth+1, nil)
		if err != nil {
			return vm.UndefValue(), err
		}
		v.Define(result, v.Atoms.Intern(key), val)
	}
	v.Define(result, v.Atoms.Intern("redirected"), vm.BoolValue(r.Redirected))
	v.Define(result, v.Atoms.Intern("body"), body)
	v.DefineGetter(result, v.Atoms.Intern("bodyUsed"), wrapHost(b, surface.BodyUsed, label+".bodyUsed"))
	for _, m := range surface.Methods {
		key := m.Key.ToStringLossy()
		v.Define(result, v.Atoms.Intern(key), wrapHost(b, m.Value.FuncVal, label+"."+key))
	}
	return vm.ObjValue(result), nil
}

// getReader is a body's getReader, made in the program rather than as a
// host function so its reader can hold closed: one promise, asked of the
// host the first time closed is read and the same from then on.
func getReader(b *HostBoundary, attach func() (hostfunc.HostValue, *hostfunc.HostFunction, bool), label string) vm.Value {
	return b.v.NativeFunction("getReader", 0, func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		// Refuse a reader other than the default one, then attach it.
		if len(args) != 0 && args[0].Kind == vm.KindObj && m.Obj(args[0].Obj()).Kind != vm.ObjNamespace {
			mode, err := m.Get(args[0].Obj(), m.Atoms.Intern("mode"))
			if err != nil {
				return vm.UndefValue(), err
			}
			if mode.Kind != vm.KindUndef {
				return vm.UndefValue(), m.ThrowTypeError("Only the default stream reader is supported.")
			}
		}
		reader, closed, ok := attach()
		if !ok {
			return vm.UndefValue(), m.ThrowTypeError("ReadableStream is locked.")
		}

		// Cross the reader, then give it the closed accessor.
		made, terr := fromHost(b, &reader, label, 0, nil)
		if terr != nil {
			return vm.UndefValue(), m.Throw(terr.val)
		}
		if made.Kind == vm.KindObj {
			cache := m.NewObject()
			get := m.NativeFunction("get closed", 0, func(m *vm.Vm, _ vm.Value, _ []vm.Value, callee vm.Id) (vm.Value, error) {
				return readerClosed(b, closed, label+".closed", m.CalleeData(callee).Obj())
			}, vm.ObjValue(cache))
			m.DefineGetter(made.Obj(), m.Atoms.Intern("closed"), get)
		}
		return made, nil
	}, vm.UndefValue())
}

// readerClosed is a reader's closed: the promise the host function closed
// returns, cached in object cache once asked for.
func readerClosed(b *HostBoundary, closed *hostfunc.HostFunction, label string, cache vm.Id) (vm.Value, error) {
	// Answer the cached promise, or ask the host and cache its promise.
	v := b.v
	key := v.Atoms.Intern("promise")
	if got, err := v.Get(cache, key); err != nil || got.Kind == vm.KindObj {
		return got, err
	}
	got, err := callHost(b, closed, label, nil)
	if err != nil {
		return vm.UndefValue(), err
	}
	if got.Kind == vm.KindObj && v.Heap.Get(got.Obj()).Promise() != nil {
		v.Define(cache, key, got)
	}
	return got, nil
}
