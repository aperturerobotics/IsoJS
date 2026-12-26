package hostfunc

// ResponseSurface is the functions of a streaming response as the program
// holds it, made once when the response crosses. The run makes the object:
// the response's fields, the bodyUsed accessor, then Methods.
type ResponseSurface struct {
	// Methods is text, json, bytes, arrayBuffer, blob, formData and clone.
	Methods []HostProperty
	// BodyUsed is the getter of the live bodyUsed accessor.
	BodyUsed *HostFunction
	// Body is the response's body, or nil when it has none.
	Body *BodySurface
	// Held is the guard of the body the functions are tied to, or nil.
	Held *SuspendGuard
}

// method is the property key holding function f.
func method(key string, f *HostFunction) HostProperty {
	return HostProperty{Key: NewHostString(key), Value: HostValue{Kind: HostKindFunction, FuncVal: f}}
}

// failing is an asynchronous function, named "", that rejects with e.
func failing(e HostValue, held *SuspendGuard) *HostFunction {
	return NewTaskHostFunction(func([]HostValue) Task { return ReadyTask(ErrResult(e)) }).Named("").BlocksSuspend(held)
}

// throwing is a synchronous function, named "", that throws e.
func throwing(e HostValue, held *SuspendGuard) *HostFunction {
	return NewHostFunction(func([]HostValue, *Call) Returned { return ReturnNow(ErrResult(e)) }).Named("").BlocksSuspend(held)
}

// getter is a live accessor's getter named name.
func getter(name string, get func() bool, held *SuspendGuard) *HostFunction {
	return NewHostFunction(func([]HostValue, *Call) Returned {
		return ReturnValue(BoolValue(get()))
	}).Named(name).BlocksSuspend(held)
}

// first is the first argument, or undefined.
func first(args []HostValue) HostValue {
	if len(args) == 0 {
		return UndefinedValue()
	}
	return args[0]
}

// Surface makes the functions of r, labeled label in a suspend's refusal.
func (r *StreamingResponse) Surface(label string) ResponseSurface {
	// Tie the functions to the body's guard while the body can still deliver
	// data.
	s := r.body
	var held *SuspendGuard
	if s != nil {
		held = NewSuspendGuard(label)
		held.streamingResponse = true
		s.mu.Lock()
		if s.ended {
			held.Release()
		} else {
			s.guards = append(s.guards, held)
		}
		s.mu.Unlock()
	}

	// The whole-body methods, then those this runtime lacks, then clone.
	var out ResponseSurface
	out.Held = held
	for _, m := range []struct {
		key  string
		kind consumeKind
	}{{"text", consumeText}, {"json", consumeJSON}, {"bytes", consumeBytes}, {"arrayBuffer", consumeArrayBuffer}} {
		kind := m.kind
		f := NewTaskHostFunction(func([]HostValue) Task {
			switch {
			case s != nil:
				return s.call(streamOp{kind: opConsume, consume: kind})
			case kind == consumeJSON:
				return ReadyTask(ErrResult(ErrorValue(NamedHostError("SyntaxError", "Unexpected end of JSON input"))))
			}
			return ReadyTask(consumed(kind, nil))
		}).Named("").BlocksSuspend(held)
		out.Methods = append(out.Methods, method(m.key, f))
	}
	out.Methods = append(out.Methods,
		method("blob", failing(unsupported("Response.blob()"), held)),
		method("formData", failing(unsupported("Response.formData()"), held)),
	)
	template := r.Clone()
	clone := NewHostFunction(func([]HostValue, *Call) Returned {
		cp := template.Clone()
		if s != nil {
			s.mu.Lock()
			other, err := s.tee()
			s.mu.Unlock()
			if err != nil {
				return ReturnNow(ErrResult(*err))
			}
			cp.body = other
		}
		return ReturnValue(HostValue{Kind: HostResponse, ResponseVal: cp})
	}).Named("").BlocksSuspend(held)
	out.Methods = append(out.Methods, method("clone", clone))
	if s == nil {
		out.BodyUsed = getter("get bodyUsed", func() bool { return false }, nil)
		return out
	}

	// The body: its live state, cancel, readers and iterators.
	out.BodyUsed = getter("get bodyUsed", func() bool {
		s.mu.Lock()
		disturbed := s.disturbed
		s.mu.Unlock()
		return disturbed
	}, held)
	out.Body = &BodySurface{
		Locked: getter("get locked", func() bool {
			s.mu.Lock()
			locked := s.reader != 0
			s.mu.Unlock()
			return locked
		}, held),
		Cancel: NewTaskHostFunction(func(args []HostValue) Task {
			return s.call(streamOp{kind: opCancelStream, reason: first(args)})
		}).Named("").Length(1).BlocksSuspend(held),
		Attach: func() (HostValue, *HostFunction, bool) { return s.attachReader(held) },
		Unsupported: []HostProperty{
			method("tee", throwing(unsupported("ReadableStream.tee()"), held)),
			method("pipeThrough", throwing(unsupported("ReadableStream.pipeThrough()"), held)),
			method("pipeTo", failing(unsupported("ReadableStream.pipeTo()"), held)),
		},
		Iterate: NewHostFunction(func([]HostValue, *Call) Returned {
			return s.iterate(held)
		}).Named("").BlocksSuspend(held),
	}
	return out
}

// attachReader makes a reader hold s: the reader's methods, and the
// function its closed asks once.
func (s *stream) attachReader(held *SuspendGuard) (HostValue, *HostFunction, bool) {
	// Attach the reader.
	s.mu.Lock()
	reader, err := s.attach()
	s.mu.Unlock()
	if err != nil {
		return HostValue{}, nil, false
	}

	// Its closed, read, cancel and releaseLock.
	closed := NewTaskHostFunction(func([]HostValue) Task {
		s.mu.Lock()
		attached := s.reader == reader
		s.mu.Unlock()
		return &closedTask{s: s, reader: reader, attached: attached}
	}).Named("").BlocksSuspend(held)
	read := NewTaskHostFunction(func([]HostValue) Task {
		return s.call(streamOp{kind: opRead, id: reader})
	}).Named("read").BlocksSuspend(held)
	cancel := NewTaskHostFunction(func(args []HostValue) Task {
		return s.call(streamOp{kind: opCancelReader, id: reader, reason: first(args)})
	}).Named("cancel").Length(1).BlocksSuspend(held)
	release := NewHostFunction(func([]HostValue, *Call) Returned {
		s.mu.Lock()
		s.release(reader)
		s.mu.Unlock()
		return ReturnValue(UndefinedValue())
	}).Named("releaseLock").BlocksSuspend(held)
	return ObjectValue(method("read", read), method("cancel", cancel), method("releaseLock", release)), closed, true
}

// iterate attaches an iterator to s and returns its next and return.
func (s *stream) iterate(held *SuspendGuard) Returned {
	// Attach the iterator.
	s.mu.Lock()
	reader, err := s.attach()
	if err != nil {
		s.mu.Unlock()
		return ReturnNow(ErrResult(*err))
	}
	iter := s.id()
	s.iters[iter] = &iterState{reader: reader}
	s.mu.Unlock()

	// Its next and return.
	next := NewTaskHostFunction(func([]HostValue) Task {
		return s.call(streamOp{kind: opNext, id: iter})
	}).Named("next").BlocksSuspend(held)
	ret := NewTaskHostFunction(func([]HostValue) Task {
		return s.call(streamOp{kind: opReturn, id: iter})
	}).Named("return").BlocksSuspend(held)
	return ReturnValue(ObjectValue(method("next", next), method("return", ret)))
}
