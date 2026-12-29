package vm

import "math/big"

// The accessors below read and write Obj.Payload by type. A getter returns
// nil when the object carries another payload. A setter stores a non-nil
// payload in place of any other; a nil one clears only its own type, as
// assigning nil to a separate field once did.

// Closure returns an ObjClosure's function, or nil.
func (o *Obj) Closure() *ClosureData {
	p, _ := o.Payload.(*ClosureData)
	return p
}

// SetClosure stores an ObjClosure's function; nil clears it.
func (o *Obj) SetClosure(p *ClosureData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*ClosureData); ok {
		o.Payload = nil
	}
}

// Native returns an ObjNative's host function, or nil.
func (o *Obj) Native() *NativeData {
	p, _ := o.Payload.(*NativeData)
	return p
}

// SetNative stores an ObjNative's host function; nil clears it.
func (o *Obj) SetNative(p *NativeData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*NativeData); ok {
		o.Payload = nil
	}
}

// Bound returns an ObjBound's target and arguments, or nil.
func (o *Obj) Bound() *BoundData {
	p, _ := o.Payload.(*BoundData)
	return p
}

// SetBound stores an ObjBound's target and arguments; nil clears it.
func (o *Obj) SetBound(p *BoundData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*BoundData); ok {
		o.Payload = nil
	}
}

// Failure returns an ObjError's failure record, or nil.
func (o *Obj) Failure() *Failure {
	p, _ := o.Payload.(*Failure)
	return p
}

// SetFailure stores an ObjError's failure record; nil clears it.
func (o *Obj) SetFailure(p *Failure) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*Failure); ok {
		o.Payload = nil
	}
}

// Gen returns an ObjGenerator's state, or nil.
func (o *Obj) Gen() *GenState {
	p, _ := o.Payload.(*GenState)
	return p
}

// SetGen stores an ObjGenerator's state; nil clears it.
func (o *Obj) SetGen(p *GenState) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*GenState); ok {
		o.Payload = nil
	}
}

// AsyncGen returns an ObjAsyncGenerator's state, or nil.
func (o *Obj) AsyncGen() *AsyncGenState {
	p, _ := o.Payload.(*AsyncGenState)
	return p
}

// SetAsyncGen stores an ObjAsyncGenerator's state; nil clears it.
func (o *Obj) SetAsyncGen(p *AsyncGenState) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*AsyncGenState); ok {
		o.Payload = nil
	}
}

// Promise returns an ObjPromise's state, or nil.
func (o *Obj) Promise() *PromiseData {
	p, _ := o.Payload.(*PromiseData)
	return p
}

// SetPromise stores an ObjPromise's state; nil clears it.
func (o *Obj) SetPromise(p *PromiseData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*PromiseData); ok {
		o.Payload = nil
	}
}

// BigInt returns an ObjBigInt's value, or nil.
func (o *Obj) BigInt() *big.Int {
	p, _ := o.Payload.(*big.Int)
	return p
}

// SetBigInt stores an ObjBigInt's value; nil clears it.
func (o *Obj) SetBigInt(p *big.Int) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*big.Int); ok {
		o.Payload = nil
	}
}

// Ns returns an ObjNamespace's module path, or nil.
func (o *Obj) Ns() *NsPath {
	p, _ := o.Payload.(*NsPath)
	return p
}

// SetNs stores an ObjNamespace's module path; nil clears it.
func (o *Obj) SetNs(p *NsPath) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*NsPath); ok {
		o.Payload = nil
	}
}

// Table returns an ObjMap's or ObjSet's entries, or nil.
func (o *Obj) Table() *OrderedMap {
	p, _ := o.Payload.(*OrderedMap)
	return p
}

// SetTable stores an ObjMap's or ObjSet's entries; nil clears it.
func (o *Obj) SetTable(p *OrderedMap) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*OrderedMap); ok {
		o.Payload = nil
	}
}

// WeakTable returns an ObjWeakMap's or ObjWeakSet's weak entries, or nil.
func (o *Obj) WeakTable() *WeakTable {
	p, _ := o.Payload.(*WeakTable)
	return p
}

// SetWeakTable stores an ObjWeakMap's or ObjWeakSet's weak entries; nil clears it.
func (o *Obj) SetWeakTable(p *WeakTable) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*WeakTable); ok {
		o.Payload = nil
	}
}

// WeakRef returns an ObjWeakRef's target record, or nil.
func (o *Obj) WeakRef() *WeakRefData {
	p, _ := o.Payload.(*WeakRefData)
	return p
}

// Finalization returns an ObjFinalization's registrations, or nil.
func (o *Obj) Finalization() *FinalizationData {
	p, _ := o.Payload.(*FinalizationData)
	return p
}

// MapIter returns an ObjMapIter's cursor, or nil.
func (o *Obj) MapIter() *MapIterData {
	p, _ := o.Payload.(*MapIterData)
	return p
}

// SetMapIter stores an ObjMapIter's cursor; nil clears it.
func (o *Obj) SetMapIter(p *MapIterData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*MapIterData); ok {
		o.Payload = nil
	}
}

// Bytes returns an ObjBytes view, or nil.
func (o *Obj) Bytes() *BytesView {
	p, _ := o.Payload.(*BytesView)
	return p
}

// SetBytes stores an ObjBytes view; nil clears it.
func (o *Obj) SetBytes(p *BytesView) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*BytesView); ok {
		o.Payload = nil
	}
}

// Decoder returns an ObjDecoder's options, or nil.
func (o *Obj) Decoder() *DecoderData {
	p, _ := o.Payload.(*DecoderData)
	return p
}

// SetDecoder stores an ObjDecoder's options; nil clears it.
func (o *Obj) SetDecoder(p *DecoderData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*DecoderData); ok {
		o.Payload = nil
	}
}

// Exotic returns an ObjExoticIter's cursor, or nil.
func (o *Obj) Exotic() *ExoticIterData {
	p, _ := o.Payload.(*ExoticIterData)
	return p
}

// SetExotic stores an ObjExoticIter's cursor; nil clears it.
func (o *Obj) SetExotic(p *ExoticIterData) {
	if p != nil {
		o.Payload = p
		return
	}
	if _, ok := o.Payload.(*ExoticIterData); ok {
		o.Payload = nil
	}
}

// storageBox holds an ObjStorage's bytes in Obj.Payload.
type storageBox struct{ b []byte }

// Storage returns an ObjStorage's raw bytes, or nil.
func (o *Obj) Storage() []byte {
	if s, ok := o.Payload.(*storageBox); ok {
		return s.b
	}
	return nil
}

// SetStorage stores an ObjStorage's raw bytes; nil clears them. Each store
// takes a new box, so an Obj copied by value never shares a later store.
func (o *Obj) SetStorage(b []byte) {
	_, ok := o.Payload.(*storageBox)
	switch {
	case b != nil:
		o.Payload = &storageBox{b: b}
	case ok:
		o.Payload = nil
	}
}

// Data returns the payload a host built-in package owns, such as the state
// of an ObjIterHelper. Only objects of the kinds such packages create carry
// one, so for them it is the whole payload.
func (o *Obj) Data() any { return o.Payload }

// SetData stores a host package's payload; nil clears the payload.
func (o *Obj) SetData(p any) { o.Payload = p }
