package vm

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
)

var snapshotMagic = [8]byte{'I', 'S', 'O', 'J', 'S', 'N', 'A', 'P'}

// IsSnapshot reports whether data begins with the IsoJS binary snapshot header.
func IsSnapshot(data []byte) bool {
	return len(data) >= len(snapshotMagic) && bytes.Equal(data[:len(snapshotMagic)], snapshotMagic[:])
}

// snapshotVersion is the header layout: magic, this version, a uint16 length
// and the writing build's identity, then the gob encoded vmSnapshot.
const snapshotVersion uint32 = 16

// isojsModule is the module whose build a snapshot is bound to.
const isojsModule = "github.com/aperturerobotics/isojs"

// Snapshot restore budgets bound memory and CPU work when decoding untrusted
// or corrupt snapshots.
const (
	// maxRestoreFlattenBytes caps cumulative bytes flattened from ropes during
	// RestoreSnapshot across atoms, shared symbols, and Map/Set string keys.
	maxRestoreFlattenBytes uint64 = 64 << 20
	// maxRestoreInternBytes caps cumulative string bytes hashed into the atom
	// and shared-symbol tables during RestoreSnapshot.
	maxRestoreInternBytes uint64 = 64 << 20
	// maxSnapObjects caps the heap object count a snapshot may declare.
	maxSnapObjects = DefaultMaxObjects
	// maxSnapAtoms caps the atom table length a snapshot may declare.
	maxSnapAtoms = DefaultMaxStrings
	// maxSnapBigIntDigits caps decimal digits accepted for a BigInt payload.
	maxSnapBigIntDigits = 1_000_000
)

// ErrSnapshotIncompatible reports a snapshot that another isojs build wrote.
// A snapshot captures opcode numbers, string table layout, and heap
// encodings, none of which are stable across builds, so a host must start
// from fresh state (or the matching build) instead of restoring it.
var ErrSnapshotIncompatible = errors.New("isojs snapshot was written by another isojs build")

// ErrSnapshotCorrupt reports a snapshot whose decoded contents are malformed,
// out of bounds, or exceed restore safety budgets.
var ErrSnapshotCorrupt = errors.New("invalid isojs snapshot")

var errInvalidSnapshotHeader = errors.New("invalid isojs snapshot header")

// snapshotBuild identifies the running isojs build: the module version and
// checksum a host pins, or the VCS revision when isojs is the main module.
// Builds that carry neither, such as tests and local replace directives,
// share the identity of their module path, so they restore each other.
var snapshotBuild = sync.OnceValue(func() string {
	// Find isojs among the dependencies, or as the main module.
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return isojsModule
	}
	mod := &info.Main
	for _, dep := range info.Deps {
		if dep.Path == isojsModule {
			mod = dep
		}
	}
	if mod.Replace != nil {
		mod = mod.Replace
	}

	// Name the version, or the revision when isojs is being built itself.
	var id strings.Builder
	id.WriteString(isojsModule + " " + mod.Path + "@" + mod.Version + " " + mod.Sum)
	if mod == &info.Main {
		for _, set := range info.Settings {
			if set.Key == "vcs.revision" || set.Key == "vcs.modified" {
				id.WriteString(" " + set.Key + "=" + set.Value)
			}
		}
	}
	return id.String()
})

type snapValue struct {
	// Kind is the value's kind, which selects the field that holds its payload.
	Kind ValueKind
	// Bool is the payload of a boolean.
	Bool bool
	// Num is the bits of the payload of a number or of a BigInt that fits an
	// int64. Gob leaves out a float that equals zero, and with it the sign of
	// -0, whose bits are also those of the smallest int64.
	Num uint64
	// Str is the payload of a string.
	Str StrID
	// Obj is the payload of an object or BigInt.
	Obj Id
	// Sym is the payload of a symbol.
	Sym uint32
	// Cell is the payload of a local closure cell or bound global cell.
	Cell uint32
}

type snapProp struct {
	// Key is the property's atom key.
	Key Atom
	// Value is the data property's value.
	Value snapValue
	// Flags is the property's attribute flags.
	Flags PropFlags
	// HasGetter reports whether the property has a getter.
	HasGetter bool
	// Getter is the getter function value, meaningful when HasGetter is set.
	Getter snapValue
	// HasSetter reports whether the property has a setter.
	HasSetter bool
	// Setter is the setter function value, meaningful when HasSetter is set.
	Setter snapValue
}

type snapMapEntry struct {
	// Key is the entry's key.
	Key snapValue
	// Val is the entry's value.
	Val snapValue
}

type snapClosure struct {
	// ProtoIdx indexes the closure's prototype in Protos.
	ProtoIdx int
	// Upvals is ClosureData.Upvals.
	Upvals []uint32
	// Home is ClosureData.Home.
	Home Id
	// This is ClosureData.This.
	This snapValue
	// Fields is ClosureData.Fields.
	Fields snapValue
}

type snapNative struct {
	// Name is NativeData.Name, which also finds the function on restore.
	Name string
	// Length is NativeData.Length.
	Length int
	// Data is NativeData.Data.
	Data snapValue
	// Resolver is NativeData.Resolver.
	Resolver ResolverKind
	// Pair numbers the resolver pair the function belongs to, from 1. It is
	// zero for a function that is not a resolver.
	Pair int
	// Settled reports whether a call has settled that pair.
	Settled bool
}

type snapBound struct {
	// Target is the bound target function.
	Target snapValue
	// This is the bound this value.
	This snapValue
	// Args is the leading arguments of the bound function.
	Args []snapValue
}

type snapReaction struct {
	// Kind is Reaction.Kind.
	Kind ReactionKind
	// Done is Reaction.Done.
	Done bool
	// Failed is Reaction.Failed.
	Failed bool
	// OnFul is Reaction.OnFul.
	OnFul snapValue
	// OnRej is Reaction.OnRej.
	OnRej snapValue
	// Derived is Reaction.Derived.
	Derived Id
	// Coroutine is Reaction.Coroutine.
	Coroutine uint32
	// Target is Reaction.Target.
	Target Id
	// Comb is Reaction.Comb.
	Comb Id
	// Index is Reaction.Index.
	Index uint32
	// GenID is Reaction.GenID.
	GenID Id
	// Made is Reaction.Made.
	Made Id
	// Close is Reaction.Close.
	Close Id
}

type snapPromise struct {
	// Status is the promise's settlement status.
	Status PromiseStatus
	// Value is the fulfilled value or rejection reason.
	Value snapValue
	// Reactions holds pending reactions attached to the promise.
	Reactions []snapReaction
	// Handled reports whether a rejection handler has been attached.
	Handled bool
	// SiteProto is one more than the index in Protos of the function the
	// promise was made in, or zero when it has no site.
	SiteProto int
	// SiteOffset is the source offset the promise was made at.
	SiteOffset uint32
}

type snapFrame struct {
	// ProtoIdx indexes Frame.Func in Protos.
	ProtoIdx int
	// PC is Frame.PC.
	PC int
	// Base is Frame.Base.
	Base int
	// Upvals is Frame.Upvals.
	Upvals []uint32
	// HBase is Frame.HBase.
	HBase uint32
	// Extra is Frame.Extra.
	Extra []snapValue
	// Argc is Frame.Argc.
	Argc uint32
	// Kind is Frame.Kind.
	Kind FrameKind
	// IsBase is Frame.IsBase.
	IsBase bool
	// Pinned is Frame.Pinned.
	Pinned bool
	// YieldPC is Frame.YieldPC.
	YieldPC uint32
	// Depth is Frame.Depth.
	Depth uint32
}

type snapSavedFrame struct {
	// Frame is the suspended frame when Parked is true.
	Frame *snapFrame
	// Parked reports whether Frame is suspended.
	Parked bool
	// Stack is the saved operand stack segment.
	Stack []snapValue
	// Handlers is the saved exception handlers.
	Handlers []Handler
	// Started reports whether the frame has run since creation.
	Started bool
	// Above holds frames parked together with Frame.
	Above []*snapFrame
	// Splits records generator stack splits among Above.
	Splits [][2]uint32
}

type snapGen struct {
	// Status is GenState.Status.
	Status GenStatus
	// Saved is GenState.Saved, or nil when done.
	Saved *snapSavedFrame
}

type snapAsyncGenRequest struct {
	// Kind is AsyncGenRequest.Kind.
	Kind uint8
	// Value is AsyncGenRequest.Value.
	Value snapValue
	// Promise is AsyncGenRequest.Promise.
	Promise Id
}

type snapAsyncAnswer struct {
	// Value is AsyncAnswer.Outcome.Value.
	Value snapValue
	// Err is AsyncAnswer.Outcome.Err.
	Err snapValue
	// IsErr is AsyncAnswer.Outcome.IsErr.
	IsErr bool
	// Done is AsyncAnswer.Done.
	Done bool
	// Set is AsyncAnswer.Set.
	Set bool
}

type snapAsyncGen struct {
	// State is AsyncGenState.State.
	State snapGen
	// Phase is AsyncGenState.Phase.
	Phase AsyncPhase
	// Queue is AsyncGenState.Queue.
	Queue []snapAsyncGenRequest
	// Answer is AsyncGenState.Answer.
	Answer snapAsyncAnswer
}

type snapMapIter struct {
	// Target is MapIterData.Target.
	Target Id
	// Pos is the live-entry cursor position, valid when Done is false.
	Pos int
	// Done reports that the iterator has reached mapIterDone.
	Done bool
	// Kind is MapIterData.Kind.
	Kind IterKind
}

type snapExoticIter struct {
	// Target is ExoticIterData.Target.
	Target Id
	// Pos is the next element index, valid when Done is false.
	Pos int
	// Done reports that the iterator has reached exoticExhausted.
	Done bool
	// Kind is ExoticIterData.Kind.
	Kind IterKind
	// Str is ExoticIterData.Str.
	Str bool
}

type snapAsyncFromSync struct {
	// Sync is asyncFromSync.sync.
	Sync Id
	// Next is asyncFromSync.next.
	Next snapValue
}

type snapHost struct {
	// Kind names the host payload type registered on the VM.
	Kind string
	// Refs holds object Ids referenced by the host payload.
	Refs []Id
	// Vals holds VM values referenced by the host payload.
	Vals []snapValue
	// Atoms holds interned atoms referenced by the host payload.
	Atoms []Atom
	// Strs holds Go strings owned by the host payload.
	Strs []string
	// Ints holds signed integer fields owned by the host payload.
	Ints []int64
	// Floats holds float64 fields owned by the host payload.
	Floats []float64
	// Bools holds boolean fields owned by the host payload.
	Bools []bool
}

type snapCoroutine struct {
	// Saved is Coroutine.Saved, or nil for a free slot.
	Saved *snapSavedFrame
	// Promise is Coroutine.Promise.
	Promise Id
}

type snapObj struct {
	// Proto is the prototype object's id.
	Proto Id
	// Kind is the object's kind.
	Kind ObjKind
	// Flags is the object's flags.
	Flags ObjFlags
	// Props is the object's own properties.
	Props []snapProp
	// Items is the array elements.
	Items []snapValue
	// Closure is the closure payload, or nil.
	Closure *snapClosure
	// Native is the native function payload, or nil.
	Native *snapNative
	// Bound is the bound function payload, or nil.
	Bound *snapBound
	// Proxy is a Proxy's target and handler, or nil.
	Proxy *ProxyData
	// Failure is the error object's failure record, or nil.
	Failure *Failure
	// Promise is the promise payload, or nil.
	Promise *snapPromise
	// BigInt is the decimal text of a BigInt object.
	BigInt string
	// Table is the entries of a Map or Set.
	Table []snapMapEntry
	// WeakRef is a WeakRef's target, or nil.
	WeakRef *snapWeakRef
	// Finalization is a FinalizationRegistry's registrations, or nil.
	Finalization *snapFinalization
	// Storage is the raw bytes of an ObjStorage object.
	Storage []byte
	// Bytes is the byte view description, or nil.
	Bytes *BytesView
	// Date is an ObjDate's time value.
	Date float64
	// RegExp is a RegExp object's pattern, flags, and lastIndex, or nil.
	RegExp *snapRegExp
	// Gen is an ObjGenerator's state, or nil.
	Gen *snapGen
	// AsyncGen is an ObjAsyncGenerator's state, or nil.
	AsyncGen *snapAsyncGen
	// MapIter is an ObjMapIter's cursor, or nil.
	MapIter *snapMapIter
	// ExoticIter is an ObjExoticIter's cursor, or nil.
	ExoticIter *snapExoticIter
	// AsyncFromSync is an ObjAsyncFromSync's payload, or nil.
	AsyncFromSync *snapAsyncFromSync
	// Decoder is an ObjDecoder's state, or nil.
	Decoder *DecoderData
	// Namespace is an ObjNamespace's path, or nil.
	Namespace *NsPath
	// Host is a HostSnapshotted payload (URL, URLSearchParams, Headers, Helper), or nil.
	Host *snapHost
}

type snapWeakRef struct {
	// Target is WeakRefData.Target.
	Target Id
}

type snapFinalization struct {
	// Callback is the cleanup callback.
	Callback snapValue
	// Cells is the registrations in order.
	Cells []snapFinalizationCell
	// Ready is the registrations of collected targets whose cleanup is due,
	// each without a target.
	Ready []snapFinalizationCell
}

type snapFinalizationCell struct {
	// Target is the registered object, or NoID in Ready.
	Target Id
	// Token is the unregister token, or NoID.
	Token Id
	// Held is the value the callback receives.
	Held snapValue
}

type snapRegExp struct {
	// Source is the pattern source text.
	Source string
	// Flags is the canonical flag string.
	Flags string
	// LastIndex is the saved lastIndex slot value.
	LastIndex float64
}

type snapProto struct {
	// Name is FuncProto.Name.
	Name Atom
	// Params is FuncProto.Params.
	Params uint32
	// Length is FuncProto.Length.
	Length uint32
	// Locals is FuncProto.Locals.
	Locals uint32
	// Code is FuncProto.Code.
	Code []Op
	// Captures is FuncProto.Captures.
	Captures []Capture
	// ICLen is the length of FuncProto.ICSlots; the slots restore empty.
	ICLen uint32
	// IsAsync is FuncProto.IsAsync.
	IsAsync bool
	// IsGen is FuncProto.IsGen.
	IsGen bool
	// IsArrow is FuncProto.IsArrow.
	IsArrow bool
	// IsCtor is FuncProto.IsCtor.
	IsCtor bool
	// IsDerived is FuncProto.IsDerived.
	IsDerived bool
	// NoExtra is FuncProto.NoExtra.
	NoExtra bool
	// Source is FuncProto.Source.
	Source uint32
	// Src is one more than the index of FuncProto.Src in vmSnapshot.Sources,
	// or 0 when the prototype keeps no text.
	Src uint32
	// Span is FuncProto.Span.
	Span [2]uint32
	// Callees is FuncProto.Callees.
	Callees [][2]uint32
	// Pos is FuncProto.Pos.
	Pos []uint32
	// Sites is FuncProto.Sites.
	Sites [][3]uint32
	// IsEntry is FuncProto.IsEntry.
	IsEntry bool
	// Implicit is FuncProto.Implicit.
	Implicit bool
	// Abandoned is FuncProto.Abandoned.
	Abandoned bool
}

type vmSnapshot struct {
	// Strs is the string table.
	Strs snapStrings
	// AtomStrs maps each atom to its string buffer.
	AtomStrs []StrID
	// Symbols lists the atoms of the symbols the program made.
	Symbols []Atom
	// SharedSymbols lists the symbols of Symbol.for, whose keys are their
	// descriptions.
	SharedSymbols []Atom
	// Names holds the VM's pre-interned names.
	Names Names
	// Consts is the constant pool.
	Consts []snapValue
	// Protos lists the function prototypes in Vm.Protos order.
	Protos []snapProto
	// Sources holds each retained program text once; snapProto.Src indexes it.
	Sources []string
	// Templates lists the tagged-template sites.
	Templates []TemplateSite
	// GlobalNames lists the global slot names.
	GlobalNames []Atom
	// Globals holds the global slot values.
	Globals []snapValue
	// GlobalKeys lists the names in GlobalMap, parallel to GlobalVals.
	GlobalKeys []Atom
	// GlobalVals holds the GlobalMap values, parallel to GlobalKeys.
	GlobalVals []snapValue
	// GlobalObj is the optional globalThis object id, or NoID.
	GlobalObj Id
	// Cells holds the captured upvalue cells.
	Cells []snapValue
	// Realm holds the intrinsic prototype ids.
	Realm Realm
	// Coroutines holds suspended async function coroutines.
	Coroutines []snapCoroutine
	// FreeCoroutines lists the reusable coroutine slot indices.
	FreeCoroutines []uint32
	// Objs holds the heap objects, indexed by id.
	Objs []snapObj
}

func encodeSnapVal(val Value) snapValue {
	// Write only the payload field that Kind names.
	sv := snapValue{Kind: val.Kind, Bool: val.Bool, Num: math.Float64bits(val.Num)}
	switch val.Kind {
	case KindStr:
		sv.Str = val.Str()
	case KindObj, KindBig:
		sv.Obj = val.Obj()
	case KindSym:
		sv.Sym = val.Sym()
	case kindCell, kindBinding:
		sv.Cell = val.ref
	}
	return sv
}

// decodeSnapVal is the inverse of encodeSnapVal.
func decodeSnapVal(sv snapValue) Value {
	val := Value{Kind: sv.Kind, Bool: sv.Bool, Num: math.Float64frombits(sv.Num)}
	switch sv.Kind {
	case KindStr:
		val.ref = uint32(sv.Str)
	case KindObj, KindBig:
		val.ref = uint32(sv.Obj)
	case KindSym:
		val.ref = sv.Sym
	case kindCell, kindBinding:
		val.ref = sv.Cell
	}
	return val
}

// encodeSnapVals encodes a slice of VM values.
func encodeSnapVals(vals []Value) []snapValue {
	if len(vals) == 0 {
		return nil
	}
	out := make([]snapValue, len(vals))
	for i, val := range vals {
		out[i] = encodeSnapVal(val)
	}
	return out
}

// decodeSnapVals decodes a slice of snapValues.
func decodeSnapVals(vals []snapValue) []Value {
	if len(vals) == 0 {
		return nil
	}
	out := make([]Value, len(vals))
	for i, sv := range vals {
		out[i] = decodeSnapVal(sv)
	}
	return out
}

// encodeSnapReaction encodes one promise Reaction.
func encodeSnapReaction(r Reaction) snapReaction {
	return snapReaction{
		Kind:      r.Kind,
		Done:      r.Done,
		Failed:    r.Failed,
		OnFul:     encodeSnapVal(r.OnFul),
		OnRej:     encodeSnapVal(r.OnRej),
		Derived:   r.Derived,
		Coroutine: r.Coroutine,
		Target:    r.Target,
		Comb:      r.Comb,
		Index:     r.Index,
		GenID:     r.GenID,
		Made:      r.Made,
		Close:     r.Close,
	}
}

// decodeSnapReaction decodes one snapReaction.
func decodeSnapReaction(r snapReaction) Reaction {
	return Reaction{
		Kind:      r.Kind,
		Done:      r.Done,
		Failed:    r.Failed,
		OnFul:     decodeSnapVal(r.OnFul),
		OnRej:     decodeSnapVal(r.OnRej),
		Derived:   r.Derived,
		Coroutine: r.Coroutine,
		Target:    r.Target,
		Comb:      r.Comb,
		Index:     r.Index,
		GenID:     r.GenID,
		Made:      r.Made,
		Close:     r.Close,
	}
}

// encodeSnapFrame encodes one suspended call frame using protoIndex.
func encodeSnapFrame(f *Frame, protoIndex map[*FuncProto]int) *snapFrame {
	if f == nil {
		return nil
	}
	idx := -1
	if pIdx, ok := protoIndex[f.Func]; ok {
		idx = pIdx
	}
	return &snapFrame{
		ProtoIdx: idx,
		PC:       f.PC,
		Base:     f.Base,
		Upvals:   slices.Clone(f.Upvals),
		HBase:    f.HBase,
		Extra:    encodeSnapVals(f.Extra),
		Argc:     f.Argc,
		Kind:     f.Kind,
		IsBase:   f.IsBase,
		Pinned:   f.Pinned,
		YieldPC:  f.YieldPC,
		Depth:    f.Depth,
	}
}

// decodeSnapFrame reconstructs one call frame from a validated snapFrame.
func decodeSnapFrame(sf *snapFrame, protos []*FuncProto) *Frame {
	if sf == nil {
		return nil
	}
	return &Frame{
		Func:    protos[sf.ProtoIdx],
		PC:      sf.PC,
		Base:    sf.Base,
		Upvals:  slices.Clone(sf.Upvals),
		HBase:   sf.HBase,
		Extra:   decodeSnapVals(sf.Extra),
		Argc:    sf.Argc,
		Kind:    sf.Kind,
		IsBase:  sf.IsBase,
		Pinned:  sf.Pinned,
		YieldPC: sf.YieldPC,
		Depth:   sf.Depth,
	}
}

// encodeSnapSavedFrame encodes a SavedFrame, omitting Frame when not parked.
func encodeSnapSavedFrame(sf *SavedFrame, protoIndex map[*FuncProto]int) *snapSavedFrame {
	// Copy the stack, handlers, and any parked frame.
	if sf == nil {
		return nil
	}
	out := &snapSavedFrame{
		Parked:   sf.Parked,
		Stack:    encodeSnapVals(sf.Stack),
		Handlers: slices.Clone(sf.Handlers),
		Started:  sf.Started,
		Splits:   slices.Clone(sf.Splits),
	}
	if sf.Parked {
		out.Frame = encodeSnapFrame(sf.Frame, protoIndex)
		if out.Frame != nil {
			out.Frame.Base = 0
			out.Frame.HBase = 0
		}
	}
	if len(sf.Above) > 0 {
		out.Above = make([]*snapFrame, len(sf.Above))
		for i, af := range sf.Above {
			out.Above[i] = encodeSnapFrame(af, protoIndex)
		}
	}
	return out
}

// decodeSnapSavedFrame reconstructs a SavedFrame from a validated snapSavedFrame.
func decodeSnapSavedFrame(sf *snapSavedFrame, protos []*FuncProto) *SavedFrame {
	if sf == nil {
		return nil
	}
	out := &SavedFrame{
		Frame:    decodeSnapFrame(sf.Frame, protos),
		Parked:   sf.Parked,
		Stack:    decodeSnapVals(sf.Stack),
		Handlers: slices.Clone(sf.Handlers),
		Started:  sf.Started,
		Splits:   slices.Clone(sf.Splits),
	}
	if len(sf.Above) > 0 {
		out.Above = make([]*Frame, len(sf.Above))
		for i, af := range sf.Above {
			out.Above[i] = decodeSnapFrame(af, protos)
		}
	}
	return out
}

// encodeSnapHost encodes a HostSnapshot for gob serialization.
func encodeSnapHost(hs HostSnapshot) *snapHost {
	return &snapHost{
		Kind:   hs.Kind,
		Refs:   slices.Clone(hs.Refs),
		Vals:   encodeSnapVals(hs.Vals),
		Atoms:  slices.Clone(hs.Atoms),
		Strs:   slices.Clone(hs.Strs),
		Ints:   slices.Clone(hs.Ints),
		Floats: slices.Clone(hs.Floats),
		Bools:  slices.Clone(hs.Bools),
	}
}

// decodeSnapHost decodes a validated snapHost into a HostSnapshot.
func decodeSnapHost(sh *snapHost) HostSnapshot {
	return HostSnapshot{
		Kind:   sh.Kind,
		Refs:   slices.Clone(sh.Refs),
		Vals:   decodeSnapVals(sh.Vals),
		Atoms:  slices.Clone(sh.Atoms),
		Strs:   slices.Clone(sh.Strs),
		Ints:   slices.Clone(sh.Ints),
		Floats: slices.Clone(sh.Floats),
		Bools:  slices.Clone(sh.Bools),
	}
}

// encodeSnapFinalization copies the registrations of d. A cleanup whose target
// is gone stays due: a restore drops the queued job, and the next collection
// queues another.
func encodeSnapFinalization(d *FinalizationData) *snapFinalization {
	return &snapFinalization{
		Callback: encodeSnapVal(d.Callback),
		Cells:    encodeSnapCells(&d.registered),
		Ready:    encodeSnapCells(&d.ready),
	}
}

// encodeSnapCells copies the cells of l without the tombstones.
func encodeSnapCells(l *finalizationList) []snapFinalizationCell {
	out := make([]snapFinalizationCell, 0, l.live)
	for _, c := range l.cells {
		if !c.dropped {
			out = append(out, snapFinalizationCell{Target: c.target, Token: c.token, Held: encodeSnapVal(c.held)})
		}
	}
	return out
}

// decodeSnapFinalization is the inverse of encodeSnapFinalization for the
// registry with object id.
func decodeSnapFinalization(id Id, s *snapFinalization) *FinalizationData {
	d := &FinalizationData{Callback: decodeSnapVal(s.Callback), id: id}
	for _, c := range s.Cells {
		d.registered.add(c.Target, decodeSnapVal(c.Held), c.Token)
	}
	for _, c := range s.Ready {
		d.ready.add(NoID, decodeSnapVal(c.Held), c.Token)
	}
	return d
}

// validate checks every index, table size, payload invariant, and restore
// budget in s against st and hostRestorers before any state in Vm is mutated.
func (s *vmSnapshot) validate(st *Strings, hostRestorers map[string]HostRestorer) error {
	// Validate top-level tables, atoms, prototypes, and realm references.
	if err := s.validateTables(st); err != nil {
		return err
	}

	// Validate every heap object and its kind-specific payload.
	if err := s.validateObjects(st, hostRestorers); err != nil {
		return err
	}

	// Enforce cumulative rope-flatten and atom-intern budgets before any Get.
	return s.validateFlattenBudget(st)
}

// validateTables validates top-level snapshot slices, atoms, prototypes,
// values, realm ids, and coroutines.
func (s *vmSnapshot) validateTables(st *Strings) error {
	// Check table sizes and parallel slice lengths first.
	if len(s.Objs) > maxSnapObjects {
		return fmt.Errorf("%w: snapshot has %d objects", ErrSnapshotCorrupt, len(s.Objs))
	}
	if len(s.AtomStrs) > maxSnapAtoms {
		return fmt.Errorf("%w: snapshot has %d atoms", ErrSnapshotCorrupt, len(s.AtomStrs))
	}
	if len(s.GlobalNames) != len(s.Globals) {
		return fmt.Errorf("%w: %d global slot names have %d values", ErrSnapshotCorrupt, len(s.GlobalNames), len(s.Globals))
	}
	if len(s.GlobalKeys) != len(s.GlobalVals) {
		return fmt.Errorf("%w: %d global names have %d values", ErrSnapshotCorrupt, len(s.GlobalKeys), len(s.GlobalVals))
	}

	// Validate atom references into the string table and symbol tables.
	numObjs := uint64(len(s.Objs))
	numStrs := uint64(st.Len())
	numAtoms := uint64(len(s.AtomStrs))
	if err := s.validateAtoms(numStrs, numAtoms); err != nil {
		return err
	}

	// Validate compiled prototypes, including overflow-safe Src and ICLen checks.
	for i, sp := range s.Protos {
		if uint64(sp.Src) > uint64(len(s.Sources)) {
			return fmt.Errorf("%w: prototype %d source index %d is out of range", ErrSnapshotCorrupt, i, sp.Src)
		}
		if uint64(sp.ICLen) > uint64(len(sp.Code)) {
			return fmt.Errorf("%w: prototype %d ICLen %d exceeds code length %d", ErrSnapshotCorrupt, i, sp.ICLen, len(sp.Code))
		}
		if numAtoms > 0 && uint64(sp.Name) >= numAtoms {
			return fmt.Errorf("%w: prototype %d name atom %d is out of range", ErrSnapshotCorrupt, i, sp.Name)
		}
	}

	// Validate Realm, GlobalObj, root value pools, and coroutines.
	if err := s.validateRealm(numObjs); err != nil {
		return err
	}
	if s.GlobalObj != NoID && uint64(s.GlobalObj) >= numObjs {
		return fmt.Errorf("%w: GlobalObj %d is out of range", ErrSnapshotCorrupt, s.GlobalObj)
	}
	if err := s.validateRootValues(numObjs, numStrs, numAtoms); err != nil {
		return err
	}
	return s.validateCoroutines(numObjs, numStrs, numAtoms)
}

// validateAtoms checks every atom table entry, symbol list, global key, and
// pre-interned Names atom.
func (s *vmSnapshot) validateAtoms(numStrs, numAtoms uint64) error {
	// Every atom must name a string slot in st.
	for a, sid := range s.AtomStrs {
		if uint64(sid) >= numStrs {
			return fmt.Errorf("%w: atom %d string %d is out of range", ErrSnapshotCorrupt, a, sid)
		}
	}

	// Symbols and shared symbols must index AtomStrs.
	for _, a := range s.Symbols {
		if uint64(a) >= numAtoms {
			return fmt.Errorf("%w: symbol %d is out of range", ErrSnapshotCorrupt, a)
		}
	}
	for _, a := range s.SharedSymbols {
		if uint64(a) >= numAtoms {
			return fmt.Errorf("%w: shared symbol %d is out of range", ErrSnapshotCorrupt, a)
		}
	}

	// Global names, global map keys, and Names must index AtomStrs.
	for _, a := range s.GlobalNames {
		if uint64(a) >= numAtoms {
			return fmt.Errorf("%w: global name atom %d is out of range", ErrSnapshotCorrupt, a)
		}
	}
	for _, a := range s.GlobalKeys {
		if uint64(a) >= numAtoms {
			return fmt.Errorf("%w: global key atom %d is out of range", ErrSnapshotCorrupt, a)
		}
	}
	return s.validateNames(numAtoms)
}

// validateNames checks that every pre-interned atom in s.Names is in range.
func (s *vmSnapshot) validateNames(numAtoms uint64) error {
	if numAtoms == 0 {
		return nil
	}
	n := &s.Names
	for _, a := range [...]Atom{
		n.Length, n.Name, n.Prototype, n.Constructor, n.Message, n.Next, n.Done,
		n.Value, n.Then, n.ToString, n.ValueOf, n.Join, n.ToJSON, n.Size,
		n.Return, n.Cause, n.Stack, n.Status, n.Reason, n.Errors, n.ByteLength,
		n.ByteOffset, n.Buffer, n.Index, n.Input, n.Groups, n.Indices,
		n.Enumerable, n.Configurable, n.Writable, n.Get, n.Set,
	} {
		if uint64(a) >= numAtoms {
			return fmt.Errorf("%w: pre-interned name atom %d is out of range", ErrSnapshotCorrupt, a)
		}
	}
	return nil
}

// validateRealm checks that every intrinsic object Id in s.Realm is NoID or in range.
func (s *vmSnapshot) validateRealm(numObjs uint64) error {
	// Check scalar intrinsic object IDs.
	r := &s.Realm
	for _, id := range [...]Id{
		r.ObjectProto, r.FunctionProto, r.ArrayProto, r.StringProto,
		r.NumberProto, r.BooleanProto, r.SymbolProto, r.ErrorProto,
		r.TypeErrorProto, r.RangeErrorProto, r.SyntaxErrorProto,
		r.ReferenceErrorProto, r.AggregateErrorProto, r.PromiseProto,
		r.PromiseThen, r.FunctionCall, r.FunctionApply, r.MapProto, r.SetProto,
		r.GeneratorProto, r.ArgumentsValues, r.ArrayValues, r.ArrayToString,
		r.ArrayJoin, r.ObjectEntries, r.IterNext, r.AsyncGeneratorProto,
		r.AsyncGenNext, r.GeneratorFunctionProto, r.AsyncFunctionProto,
		r.AsyncGeneratorFunctionProto, r.AsyncFromSyncProto, r.AsyncIterProto,
		r.IterProto, r.URIErrorProto, r.DecoderProto, r.RegExpProto,
		r.BigIntProto, r.URLProto, r.SearchParamsProto, r.HeadersProto,
		r.BufferProto, r.IterHelperProto, r.IterHelperNext, r.DateProto, r.MathObj, r.JSONObj,
		r.CryptoObj, r.EncoderProto,
	} {
		if id != NoID && uint64(id) >= numObjs {
			return fmt.Errorf("%w: realm object %d is out of range", ErrSnapshotCorrupt, id)
		}
	}

	// Check typed-array prototype and constructor tables.
	for _, id := range r.BytesProtos {
		if id != NoID && uint64(id) >= numObjs {
			return fmt.Errorf("%w: realm byte prototype %d is out of range", ErrSnapshotCorrupt, id)
		}
	}
	for _, id := range r.BytesCtors {
		if id != NoID && uint64(id) >= numObjs {
			return fmt.Errorf("%w: realm byte constructor %d is out of range", ErrSnapshotCorrupt, id)
		}
	}
	return nil
}

// validateRootValues checks every snapValue in Consts, Globals, GlobalVals, and Cells.
func (s *vmSnapshot) validateRootValues(numObjs, numStrs, numAtoms uint64) error {
	numCells := uint64(len(s.Cells))
	for _, pool := range [...][]snapValue{s.Consts, s.Globals, s.GlobalVals, s.Cells} {
		for _, sv := range pool {
			if err := s.validateValue(sv, numObjs, numStrs, numCells, numAtoms); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateCoroutines checks suspended coroutine records and free coroutine slots.
func (s *vmSnapshot) validateCoroutines(numObjs, numStrs, numAtoms uint64) error {
	numCells := uint64(len(s.Cells))
	for i, co := range s.Coroutines {
		if co.Promise != NoID && uint64(co.Promise) >= numObjs {
			return fmt.Errorf("%w: coroutine %d promise %d is out of range", ErrSnapshotCorrupt, i, co.Promise)
		}
		if err := s.validateSavedFrame(co.Saved, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	for _, idx := range s.FreeCoroutines {
		if uint64(idx) >= uint64(len(s.Coroutines)) {
			return fmt.Errorf("%w: free coroutine index %d is out of range", ErrSnapshotCorrupt, idx)
		}
	}
	return nil
}

// validateValue checks that sv has a valid ValueKind and in-bounds reference.
func (s *vmSnapshot) validateValue(sv snapValue, numObjs, numStrs, numCells, numAtoms uint64) error {
	switch sv.Kind {
	case KindUndef, KindNull, KindBool, KindNum, KindUninit:
		return nil
	case KindStr:
		if uint64(sv.Str) >= numStrs {
			return fmt.Errorf("%w: string value %d is out of range", ErrSnapshotCorrupt, sv.Str)
		}
	case KindObj:
		if uint64(sv.Obj) >= numObjs {
			return fmt.Errorf("%w: object value %d is out of range", ErrSnapshotCorrupt, sv.Obj)
		}
	case KindBig:
		if sv.Obj&BigInline == 0 {
			if uint64(sv.Obj) >= numObjs || s.Objs[sv.Obj].Kind != ObjBigInt || s.Objs[sv.Obj].BigInt == "" {
				return fmt.Errorf("%w: BigInt object value %d is invalid", ErrSnapshotCorrupt, sv.Obj)
			}
		}
	case KindSym:
		if uint64(sv.Sym) >= numAtoms {
			return fmt.Errorf("%w: symbol value %d is out of range", ErrSnapshotCorrupt, sv.Sym)
		}
	case kindCell, kindBinding:
		if uint64(sv.Cell) >= numCells {
			return fmt.Errorf("%w: closure cell %d is out of range", ErrSnapshotCorrupt, sv.Cell)
		}
	default:
		return fmt.Errorf("%w: unknown value kind %d", ErrSnapshotCorrupt, sv.Kind)
	}
	return nil
}

// validateSavedFrame checks a suspended frame record, its stack, handlers, and above frames.
func (s *vmSnapshot) validateSavedFrame(sf *snapSavedFrame, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Skip empty saved frames, then validate the stack and handler heights.
	if sf == nil {
		return nil
	}
	stackLen := uint64(len(sf.Stack))
	for _, sv := range sf.Stack {
		if err := s.validateValue(sv, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	for _, h := range sf.Handlers {
		if uint64(h.SP) > stackLen {
			return fmt.Errorf("%w: handler stack height %d exceeds saved stack %d", ErrSnapshotCorrupt, h.SP, stackLen)
		}
	}

	// Validate the parked frame and any frames parked above it.
	if sf.Parked && sf.Frame == nil {
		return fmt.Errorf("%w: parked SavedFrame has no frame", ErrSnapshotCorrupt)
	}
	if sf.Frame != nil {
		if sf.Frame.HBase != 0 {
			return fmt.Errorf("%w: saved base frame HBase %d must be zero", ErrSnapshotCorrupt, sf.Frame.HBase)
		}
		if err := s.validateFrame(sf.Frame, stackLen, uint64(len(sf.Handlers)), numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	for _, af := range sf.Above {
		if af == nil {
			return fmt.Errorf("%w: nil frame in SavedFrame.Above", ErrSnapshotCorrupt)
		}
		if err := s.validateFrame(af, stackLen, uint64(len(sf.Handlers)), numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}

	// Validate each exception handler PC against its owning frame and validate Splits.
	if err := s.validateSavedHandlers(sf, stackLen); err != nil {
		return err
	}
	for _, sp := range sf.Splits {
		if uint64(sp[0]) >= uint64(len(sf.Above)) || uint64(sp[1]) > stackLen {
			return fmt.Errorf("%w: saved frame split %v is out of range", ErrSnapshotCorrupt, sp)
		}
	}
	return nil
}

// validateSavedHandlers checks that every handler PC in sf lies within the code
// of the frame that owns that handler slice.
func (s *vmSnapshot) validateSavedHandlers(sf *snapSavedFrame, _ uint64) error {
	// No handlers need no frame ownership check.
	if len(sf.Handlers) == 0 {
		return nil
	}
	if sf.Frame == nil {
		return fmt.Errorf("%w: saved handlers have no owning frame", ErrSnapshotCorrupt)
	}

	// Walk the base frame and any above frames in HBase order.
	frames := make([]*snapFrame, 0, 1+len(sf.Above))
	frames = append(frames, sf.Frame)
	frames = append(frames, sf.Above...)
	for idx, f := range frames {
		start := int(f.HBase)
		end := len(sf.Handlers)
		if idx+1 < len(frames) {
			end = int(frames[idx+1].HBase)
		}
		if end < start {
			return fmt.Errorf("%w: saved frame HBase decreases from %d to %d", ErrSnapshotCorrupt, start, end)
		}
		codeLen := uint64(len(s.Protos[f.ProtoIdx].Code))
		for _, h := range sf.Handlers[start:end] {
			if uint64(h.PC) > codeLen {
				return fmt.Errorf("%w: handler PC %d exceeds code length %d", ErrSnapshotCorrupt, h.PC, codeLen)
			}
		}
	}
	return nil
}

// validateFrame checks a single snapFrame against prototype, cell, stack, and object bounds.
func (s *vmSnapshot) validateFrame(f *snapFrame, stackLen, handlerLen, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Check prototype, program counter, yield PC, and stack/handler bases.
	if f.ProtoIdx < 0 || f.ProtoIdx >= len(s.Protos) {
		return fmt.Errorf("%w: frame prototype %d is out of range", ErrSnapshotCorrupt, f.ProtoIdx)
	}
	codeLen := uint64(len(s.Protos[f.ProtoIdx].Code))
	if f.PC < 0 || uint64(f.PC) > codeLen {
		return fmt.Errorf("%w: frame PC %d exceeds code length %d", ErrSnapshotCorrupt, f.PC, codeLen)
	}
	if f.YieldPC != NoYield && uint64(f.YieldPC) >= codeLen {
		return fmt.Errorf("%w: frame YieldPC %d is out of range", ErrSnapshotCorrupt, f.YieldPC)
	}
	if f.Base < 0 || uint64(f.Base) > stackLen || uint64(f.HBase) > handlerLen {
		return fmt.Errorf("%w: frame base %d or HBase %d is out of range", ErrSnapshotCorrupt, f.Base, f.HBase)
	}

	// Check captured upvalue cell indices and extra argument values.
	for _, u := range f.Upvals {
		if uint64(u) >= numCells {
			return fmt.Errorf("%w: frame upvalue cell %d is out of range", ErrSnapshotCorrupt, u)
		}
	}
	for _, ev := range f.Extra {
		if err := s.validateValue(ev, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}

	// Check FrameKind object and coroutine references.
	if f.Kind.GenID != NoID && uint64(f.Kind.GenID) >= numObjs {
		return fmt.Errorf("%w: frame generator %d is out of range", ErrSnapshotCorrupt, f.Kind.GenID)
	}
	if f.Kind.Resume.CollectID != NoID && uint64(f.Kind.Resume.CollectID) >= numObjs {
		return fmt.Errorf("%w: frame resume target %d is out of range", ErrSnapshotCorrupt, f.Kind.Resume.CollectID)
	}
	if f.Kind.Tag == FrameKindAsync && uint64(f.Kind.Coroutine) >= uint64(len(s.Coroutines)) {
		return fmt.Errorf("%w: frame coroutine %d is out of range", ErrSnapshotCorrupt, f.Kind.Coroutine)
	}
	return nil
}

// validateReaction checks every field of a snapReaction.
func (s *vmSnapshot) validateReaction(r snapReaction, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Check reaction kind and handler values.
	if r.Kind > ReactionCleanup {
		return fmt.Errorf("%w: unknown promise reaction kind %d", ErrSnapshotCorrupt, r.Kind)
	}
	if err := s.validateValue(r.OnFul, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}
	if err := s.validateValue(r.OnRej, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Check every object reference and any coroutine reference.
	for _, id := range [...]Id{r.Derived, r.Target, r.Comb, r.GenID, r.Made, r.Close} {
		if id != NoID && uint64(id) >= numObjs {
			return fmt.Errorf("%w: promise reaction object %d is out of range", ErrSnapshotCorrupt, id)
		}
	}
	if r.Kind == ReactionAwait && uint64(r.Coroutine) >= uint64(len(s.Coroutines)) {
		return fmt.Errorf("%w: promise reaction coroutine %d is out of range", ErrSnapshotCorrupt, r.Coroutine)
	}
	return nil
}

// validateObjects checks every object in s.Objs.
func (s *vmSnapshot) validateObjects(st *Strings, hostRestorers map[string]HostRestorer) error {
	// Compute arena bounds once and validate every heap object against them.
	numObjs := uint64(len(s.Objs))
	numStrs := uint64(st.Len())
	numCells := uint64(len(s.Cells))
	numAtoms := uint64(len(s.AtomStrs))
	for i := range s.Objs {
		if err := s.validateObject(i, &s.Objs[i], numObjs, numStrs, numCells, numAtoms, hostRestorers); err != nil {
			return err
		}
	}
	return nil
}

// validateObject validates one snapObj's header, properties, items, and payloads.
func (s *vmSnapshot) validateObject(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64, hostRestorers map[string]HostRestorer) error {
	// Validate prototype, kind, own properties, and array items.
	if so.Proto != NoID && uint64(so.Proto) >= numObjs {
		return fmt.Errorf("%w: object %d prototype %d is out of range", ErrSnapshotCorrupt, i, so.Proto)
	}
	if so.Kind > ObjFinalization {
		return fmt.Errorf("%w: object %d has unknown kind %d", ErrSnapshotCorrupt, i, so.Kind)
	}
	if err := s.validatePropsAndItems(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Validate core callable, proxy, error, promise, BigInt, and collection payloads.
	if err := s.validateCorePayloads(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Validate weak, byte, generator, iterator, decoder, namespace, and host payloads.
	if err := s.validateWeakAndBytes(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}
	return s.validateExtendedPayloads(i, so, numObjs, numStrs, numCells, numAtoms, hostRestorers)
}

// validatePropsAndItems checks all property keys/values/accessors and array items of so.
func (s *vmSnapshot) validatePropsAndItems(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Check every own property key, value, getter, and setter.
	for _, sp := range so.Props {
		if uint64(sp.Key) >= numAtoms {
			return fmt.Errorf("%w: object %d property key %d is out of range", ErrSnapshotCorrupt, i, sp.Key)
		}
		if err := s.validateValue(sp.Value, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		if sp.HasGetter {
			if err := s.validateValue(sp.Getter, numObjs, numStrs, numCells, numAtoms); err != nil {
				return err
			}
		}
		if sp.HasSetter {
			if err := s.validateValue(sp.Setter, numObjs, numStrs, numCells, numAtoms); err != nil {
				return err
			}
		}
	}

	// Check every array element or wrapper primitive value.
	for _, it := range so.Items {
		if err := s.validateValue(it, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	return nil
}

// validateCorePayloads checks closure, native, bound, proxy, error, promise,
// BigInt, and Map/Set/WeakMap/WeakSet table payloads.
func (s *vmSnapshot) validateCorePayloads(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Validate callable payloads (closure, native, bound).
	if err := s.validateCallablePayloads(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Validate Proxy, Failure, Promise, BigInt, and Table payloads.
	if (so.Kind == ObjProxy) != (so.Proxy != nil) {
		return fmt.Errorf("%w: object %d does not match its Proxy data", ErrSnapshotCorrupt, i)
	}
	if so.Proxy != nil {
		if uint64(so.Proxy.Target) >= numObjs || (so.Proxy.Handler != NoID && uint64(so.Proxy.Handler) >= numObjs) {
			return fmt.Errorf("%w: Proxy %d references an object out of range", ErrSnapshotCorrupt, i)
		}
	}
	if so.Failure != nil && so.Kind != ObjError {
		return fmt.Errorf("%w: object %d carries Failure data for non-error kind", ErrSnapshotCorrupt, i)
	}
	if err := s.validatePromiseAndBigInt(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}
	return s.validateTable(i, so, numObjs, numStrs, numCells, numAtoms)
}

// validateCallablePayloads checks closure, native, and bound payloads on so.
func (s *vmSnapshot) validateCallablePayloads(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Validate ClosureData prototype index, upvalue cells, home object, and values.
	if (so.Kind == ObjClosure) != (so.Closure != nil) {
		return fmt.Errorf("%w: object %d does not match its Closure data", ErrSnapshotCorrupt, i)
	}
	if c := so.Closure; c != nil {
		if c.ProtoIdx < 0 || c.ProtoIdx >= len(s.Protos) {
			return fmt.Errorf("%w: closure %d prototype %d is out of range", ErrSnapshotCorrupt, i, c.ProtoIdx)
		}
		for _, u := range c.Upvals {
			if uint64(u) >= numCells {
				return fmt.Errorf("%w: closure %d upvalue cell %d is out of range", ErrSnapshotCorrupt, i, u)
			}
		}
		if c.Home != NoID && uint64(c.Home) >= numObjs {
			return fmt.Errorf("%w: closure %d home %d is out of range", ErrSnapshotCorrupt, i, c.Home)
		}
		if err := s.validateValue(c.This, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		if err := s.validateValue(c.Fields, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}

	// Validate NativeData and BoundData.
	if (so.Kind == ObjNative) != (so.Native != nil) {
		return fmt.Errorf("%w: object %d does not match its Native data", ErrSnapshotCorrupt, i)
	}
	if n := so.Native; n != nil {
		if n.Resolver > ResolverReject || n.Pair < 0 {
			return fmt.Errorf("%w: native %d has invalid resolver metadata", ErrSnapshotCorrupt, i)
		}
		if err := s.validateValue(n.Data, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	if (so.Kind == ObjBound) != (so.Bound != nil) {
		return fmt.Errorf("%w: object %d does not match its Bound data", ErrSnapshotCorrupt, i)
	}
	if b := so.Bound; b != nil {
		if err := s.validateValue(b.Target, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		if err := s.validateValue(b.This, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		for _, a := range b.Args {
			if err := s.validateValue(a, numObjs, numStrs, numCells, numAtoms); err != nil {
				return err
			}
		}
	}
	return nil
}

// validatePromiseAndBigInt checks Promise and BigInt payloads on so.
func (s *vmSnapshot) validatePromiseAndBigInt(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Validate Promise status, value, site prototype, and reactions.
	if (so.Kind == ObjPromise) != (so.Promise != nil) {
		return fmt.Errorf("%w: object %d does not match its Promise data", ErrSnapshotCorrupt, i)
	}
	if p := so.Promise; p != nil {
		if p.Status > PromiseRejected || p.SiteProto < 0 || p.SiteProto > len(s.Protos) {
			return fmt.Errorf("%w: promise %d has invalid status or site", ErrSnapshotCorrupt, i)
		}
		if err := s.validateValue(p.Value, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		for _, r := range p.Reactions {
			if err := s.validateReaction(r, numObjs, numStrs, numCells, numAtoms); err != nil {
				return err
			}
		}
	}

	// Validate BigInt presence, digit cap, and decimal syntax.
	if (so.Kind == ObjBigInt) != (so.BigInt != "") {
		return fmt.Errorf("%w: object %d does not match its BigInt data", ErrSnapshotCorrupt, i)
	}
	if so.BigInt != "" {
		if len(so.BigInt) > maxSnapBigIntDigits {
			return fmt.Errorf("%w: BigInt %d exceeds digit limit", ErrSnapshotCorrupt, i)
		}
		if _, ok := new(big.Int).SetString(so.BigInt, 10); !ok {
			return fmt.Errorf("%w: BigInt %d is not a valid decimal integer", ErrSnapshotCorrupt, i)
		}
	}
	return nil
}

// validateTable checks Map, Set, WeakMap, and WeakSet table entries.
func (s *vmSnapshot) validateTable(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Require a collection kind when entries are present, and validate every entry.
	if len(so.Table) == 0 {
		return nil
	}
	isWeak := so.Kind == ObjWeakMap || so.Kind == ObjWeakSet
	if !isWeak && so.Kind != ObjMap && so.Kind != ObjSet {
		return fmt.Errorf("%w: object %d carries table entries for non-collection kind", ErrSnapshotCorrupt, i)
	}
	for j, e := range so.Table {
		if err := s.validateValue(e.Key, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		if err := s.validateValue(e.Val, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		if isWeak && (e.Key.Kind != KindObj || uint64(e.Key.Obj) >= numObjs) {
			return fmt.Errorf("%w: weak collection %d entry %d key is not a valid heap object", ErrSnapshotCorrupt, i, j)
		}
	}
	return nil
}

// validateWeakAndBytes checks WeakRef, FinalizationRegistry, Storage, BytesView, and RegExp payloads.
func (s *vmSnapshot) validateWeakAndBytes(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Validate WeakRef and FinalizationRegistry references and values.
	if err := s.validateWeakObj(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Validate ObjStorage, ObjBytes, and RegExp payloads.
	if so.Storage != nil && so.Kind != ObjStorage {
		return fmt.Errorf("%w: object %d carries Storage bytes for non-storage kind", ErrSnapshotCorrupt, i)
	}
	if (so.Kind == ObjBytes) != (so.Bytes != nil) {
		return fmt.Errorf("%w: object %d does not match its BytesView data", ErrSnapshotCorrupt, i)
	}
	if b := so.Bytes; b != nil {
		if err := s.validateBytesView(i, b, numObjs); err != nil {
			return err
		}
	}
	if so.RegExp != nil && so.Kind != ObjOrdinary {
		return fmt.Errorf("%w: object %d carries RegExp data for non-ordinary kind", ErrSnapshotCorrupt, i)
	}
	return nil
}

// validateWeakObj checks WeakRef and FinalizationRegistry invariants on so.
func (s *vmSnapshot) validateWeakObj(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Each weak kind must match its payload presence.
	if (so.Kind == ObjWeakRef) != (so.WeakRef != nil) {
		return fmt.Errorf("%w: object %d does not match its WeakRef data", ErrSnapshotCorrupt, i)
	}
	if (so.Kind == ObjFinalization) != (so.Finalization != nil) {
		return fmt.Errorf("%w: object %d does not match its FinalizationRegistry data", ErrSnapshotCorrupt, i)
	}
	if w := so.WeakRef; w != nil && w.Target != NoID && uint64(w.Target) >= numObjs {
		return fmt.Errorf("%w: the target of WeakRef %d is out of range", ErrSnapshotCorrupt, i)
	}
	if so.Finalization == nil {
		return nil
	}

	// Validate the registry callback, live registrations, and due cleanups.
	if err := s.validateValue(so.Finalization.Callback, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}
	for j, c := range so.Finalization.Cells {
		if uint64(c.Target) >= numObjs {
			return fmt.Errorf("%w: target %d of FinalizationRegistry %d is out of range", ErrSnapshotCorrupt, j, i)
		}
		if c.Token != NoID && uint64(c.Token) >= numObjs {
			return fmt.Errorf("%w: token %d of FinalizationRegistry %d is out of range", ErrSnapshotCorrupt, j, i)
		}
		if err := s.validateValue(c.Held, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	for j, c := range so.Finalization.Ready {
		if c.Target != NoID {
			return fmt.Errorf("%w: due cleanup %d of FinalizationRegistry %d has a target", ErrSnapshotCorrupt, j, i)
		}
		if c.Token != NoID && uint64(c.Token) >= numObjs {
			return fmt.Errorf("%w: token of due cleanup %d of FinalizationRegistry %d is out of range", ErrSnapshotCorrupt, j, i)
		}
		if err := s.validateValue(c.Held, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	return nil
}

// validateBytesView checks that BytesView b lies within its backing ObjStorage.
func (s *vmSnapshot) validateBytesView(i int, b *BytesView, numObjs uint64) error {
	// Check element kind, non-negative bounds, and detached views.
	if b.Elem > BytesElemBigUint64 || b.Start < 0 || b.Len < 0 {
		return fmt.Errorf("%w: BytesView %d has invalid element kind or bounds", ErrSnapshotCorrupt, i)
	}
	if b.Store == NoID {
		if b.Start != 0 || b.Len != 0 {
			return fmt.Errorf("%w: detached BytesView %d has non-zero bounds", ErrSnapshotCorrupt, i)
		}
		return nil
	}

	// Verify the backing ObjStorage exists and covers Start + Len*ElemSize.
	if uint64(b.Store) >= numObjs || s.Objs[b.Store].Kind != ObjStorage {
		return fmt.Errorf("%w: BytesView %d store %d is not a valid storage object", ErrSnapshotCorrupt, i, b.Store)
	}
	storeLen := uint64(len(s.Objs[b.Store].Storage))
	elemSize := uint64(ElemSize(b.Elem))
	if uint64(b.Start) > storeLen || uint64(b.Len) > (storeLen-uint64(b.Start))/elemSize {
		return fmt.Errorf("%w: BytesView %d exceeds backing storage length %d", ErrSnapshotCorrupt, i, storeLen)
	}
	return nil
}

// validateExtendedPayloads checks generator, async generator, iterator,
// asyncFromSync, decoder, namespace, and host payloads on so.
func (s *vmSnapshot) validateExtendedPayloads(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64, hostRestorers map[string]HostRestorer) error {
	// Validate generator and async generator payloads.
	if err := s.validateGeneratorPayloads(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Validate MapIter, ExoticIter, AsyncFromSync, Decoder, and Namespace payloads.
	if err := s.validateIterAndMiscPayloads(i, so, numObjs, numStrs, numCells, numAtoms); err != nil {
		return err
	}

	// Validate host-owned payloads and check that a restorer is registered.
	if so.Kind == ObjIterHelper && so.Host == nil {
		return fmt.Errorf("%w: IteratorHelper %d is missing its payload", ErrSnapshotCorrupt, i)
	}
	if so.Host == nil {
		return nil
	}
	if so.Kind != ObjHost && so.Kind != ObjIterHelper {
		return fmt.Errorf("%w: object %d carries Host payload for kind %d", ErrSnapshotCorrupt, i, so.Kind)
	}
	if hostRestorers == nil || hostRestorers[so.Host.Kind] == nil {
		return fmt.Errorf("%w: no host restorer registered for %q", ErrSnapshotCorrupt, so.Host.Kind)
	}
	for _, ref := range so.Host.Refs {
		if ref != NoID && uint64(ref) >= numObjs {
			return fmt.Errorf("%w: host payload %d ref %d is out of range", ErrSnapshotCorrupt, i, ref)
		}
	}
	for _, sv := range so.Host.Vals {
		if err := s.validateValue(sv, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	for _, a := range so.Host.Atoms {
		if uint64(a) >= numAtoms {
			return fmt.Errorf("%w: host payload %d atom %d is out of range", ErrSnapshotCorrupt, i, a)
		}
	}
	return nil
}

// validateGeneratorPayloads checks ObjGenerator and ObjAsyncGenerator payloads on so.
func (s *vmSnapshot) validateGeneratorPayloads(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Validate synchronous generator state.
	if (so.Kind == ObjGenerator) != (so.Gen != nil) {
		return fmt.Errorf("%w: object %d does not match its Generator data", ErrSnapshotCorrupt, i)
	}
	if g := so.Gen; g != nil {
		if g.Status > GenDone || g.Status == GenRunning {
			return fmt.Errorf("%w: generator %d has invalid status %d", ErrSnapshotCorrupt, i, g.Status)
		}
		if err := s.validateSavedFrame(g.Saved, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}

	// Validate asynchronous generator state, queue, and pending answer.
	if (so.Kind == ObjAsyncGenerator) != (so.AsyncGen != nil) {
		return fmt.Errorf("%w: object %d does not match its AsyncGenerator data", ErrSnapshotCorrupt, i)
	}
	if ag := so.AsyncGen; ag != nil {
		if ag.State.Status > GenDone || ag.State.Status == GenRunning || ag.Phase > AsyncCompleted {
			return fmt.Errorf("%w: async generator %d has invalid state or phase", ErrSnapshotCorrupt, i)
		}
		if err := s.validateSavedFrame(ag.State.Saved, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		for _, req := range ag.Queue {
			if req.Promise != NoID && uint64(req.Promise) >= numObjs {
				return fmt.Errorf("%w: async generator %d request promise %d is out of range", ErrSnapshotCorrupt, i, req.Promise)
			}
			if err := s.validateValue(req.Value, numObjs, numStrs, numCells, numAtoms); err != nil {
				return err
			}
		}
		if err := s.validateValue(ag.Answer.Value, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
		if err := s.validateValue(ag.Answer.Err, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	return nil
}

// validateIterAndMiscPayloads checks MapIter, ExoticIter, AsyncFromSync,
// Decoder, and Namespace payloads on so.
func (s *vmSnapshot) validateIterAndMiscPayloads(i int, so *snapObj, numObjs, numStrs, numCells, numAtoms uint64) error {
	// Validate MapIter and ExoticIter cursors.
	if (so.Kind == ObjMapIter) != (so.MapIter != nil) {
		return fmt.Errorf("%w: object %d does not match its MapIter data", ErrSnapshotCorrupt, i)
	}
	if mi := so.MapIter; mi != nil {
		if (mi.Target != NoID && uint64(mi.Target) >= numObjs) || mi.Kind > IterEntries || (!mi.Done && mi.Pos < 0) {
			return fmt.Errorf("%w: MapIter %d has invalid cursor", ErrSnapshotCorrupt, i)
		}
	}
	if (so.Kind == ObjExoticIter) != (so.ExoticIter != nil) {
		return fmt.Errorf("%w: object %d does not match its ExoticIter data", ErrSnapshotCorrupt, i)
	}
	if ei := so.ExoticIter; ei != nil {
		if (ei.Target != NoID && uint64(ei.Target) >= numObjs) || ei.Kind > IterEntries || (!ei.Done && ei.Pos < 0) {
			return fmt.Errorf("%w: ExoticIter %d has invalid cursor", ErrSnapshotCorrupt, i)
		}
	}

	// Validate AsyncFromSync, Decoder, and Namespace payloads.
	if (so.Kind == ObjAsyncFromSync) != (so.AsyncFromSync != nil) {
		return fmt.Errorf("%w: object %d does not match its AsyncFromSync data", ErrSnapshotCorrupt, i)
	}
	if afs := so.AsyncFromSync; afs != nil {
		if uint64(afs.Sync) >= numObjs {
			return fmt.Errorf("%w: AsyncFromSync %d target %d is out of range", ErrSnapshotCorrupt, i, afs.Sync)
		}
		if err := s.validateValue(afs.Next, numObjs, numStrs, numCells, numAtoms); err != nil {
			return err
		}
	}
	if (so.Kind == ObjDecoder) != (so.Decoder != nil) {
		return fmt.Errorf("%w: object %d does not match its Decoder data", ErrSnapshotCorrupt, i)
	}
	if (so.Kind == ObjNamespace) != (so.Namespace != nil) {
		return fmt.Errorf("%w: object %d does not match its Namespace data", ErrSnapshotCorrupt, i)
	}
	if ns := so.Namespace; ns != nil {
		if uint64(ns.Name) >= numAtoms || (ns.Parent != NoID && uint64(ns.Parent) >= numObjs) {
			return fmt.Errorf("%w: Namespace %d has out-of-range atom or parent", ErrSnapshotCorrupt, i)
		}
	}
	return nil
}

// validateFlattenBudget ensures that flattening ropes referenced by atoms,
// shared symbols, and Map/Set string keys cannot exceed maxRestoreFlattenBytes
// and that interning atoms cannot exceed maxRestoreInternBytes. It runs before
// any st.Get call so a rope bomb fails closed with zero flattening allocation.
func (s *vmSnapshot) validateFlattenBudget(st *Strings) error {
	// Mark symbol atoms so non-symbol atom interning skips them.
	symSet := make(map[Atom]struct{}, len(s.Symbols))
	for _, a := range s.Symbols {
		symSet[a] = struct{}{}
	}

	// Charge each distinct rope once for flattening and charge interned bytes.
	seenRope := make([]uint64, (st.Len()+63)/64)
	var flattenTotal, internTotal uint64
	chargeRope := func(sid StrID) error {
		// Skip flat strings and ropes already charged.
		e := st.bufs.At(int(sid))
		if !e.isRope() {
			return nil
		}
		w, bit := sid>>6, uint64(1)<<(sid&63)
		if seenRope[w]&bit != 0 {
			return nil
		}
		seenRope[w] |= bit

		// Enforce the cumulative flattened-rope byte budget without overflow.
		sz := uint64(e.ByteLen)
		if sz > maxRestoreFlattenBytes-flattenTotal {
			return fmt.Errorf("%w: flattened rope bytes exceed restore budget %d", ErrSnapshotCorrupt, maxRestoreFlattenBytes)
		}
		flattenTotal += sz
		return nil
	}

	// Account for every non-symbol atom and shared symbol.
	for a, sid := range s.AtomStrs {
		if _, isSym := symSet[Atom(a)]; isSym {
			continue
		}
		if err := chargeRope(sid); err != nil {
			return err
		}
		sz := uint64(entryLen(st.bufs.At(int(sid))))
		if sz > maxRestoreInternBytes-internTotal {
			return fmt.Errorf("%w: interned atom bytes exceed restore budget %d", ErrSnapshotCorrupt, maxRestoreInternBytes)
		}
		internTotal += sz
	}
	for _, a := range s.SharedSymbols {
		sid := s.AtomStrs[a]
		if err := chargeRope(sid); err != nil {
			return err
		}
		sz := uint64(entryLen(st.bufs.At(int(sid))))
		if sz > maxRestoreInternBytes-internTotal {
			return fmt.Errorf("%w: interned symbol bytes exceed restore budget %d", ErrSnapshotCorrupt, maxRestoreInternBytes)
		}
		internTotal += sz
	}

	// Account for string keys in Map and Set tables, which MapKey flattens.
	for i := range s.Objs {
		so := &s.Objs[i]
		if so.Kind != ObjMap && so.Kind != ObjSet {
			continue
		}
		for _, e := range so.Table {
			if e.Key.Kind == KindStr {
				if err := chargeRope(e.Key.Str); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// sourceIndex returns src's 1-based slot in sources, appending it on first
// use, so each program's text is stored once however many prototypes it has.
func sourceIndex(src *string, index map[*string]uint32, sources *[]string) uint32 {
	// A program already stored keeps its slot.
	if i, ok := index[src]; ok {
		return i
	}

	// The first prototype of a program stores its text.
	*sources = append(*sources, *src)
	i := uint32(len(*sources))
	index[src] = i
	return i
}

// SaveSnapshot serializes the VM's persistent state (strings, atoms, constants,
// compiled prototypes, globals, upvalue cells, realm, coroutines, and heap
// objects) into a self-contained binary blob suitable for RestoreSnapshot. It
// marks the heap once to leave out the text of strings the program can no
// longer reach.
func (v *Vm) SaveSnapshot() ([]byte, error) {
	// Index every prototype by pointer for closure and frame encoding, storing
	// each program's source text once.
	protoIndex := make(map[*FuncProto]int, len(v.Protos))
	protos := make([]snapProto, len(v.Protos))
	srcIndex := make(map[*string]uint32)
	var sources []string
	for i, fp := range v.Protos {
		protoIndex[fp] = i
		protos[i] = encodeSnapProto(fp, srcIndex, &sources)
	}

	// Mark live strings, objects, and cells so unreachable garbage and its
	// strings are omitted rather than written with dangling string IDs.
	keep := func(StrID) bool { return true }
	reached := func(Id) bool { return true }
	cellReached := func(int) bool { return true }
	if live, err := v.markLive(); err == nil {
		keep = func(id StrID) bool { return id < v.gc.baseStrs || live.hasStr(id) }
		reached = live.hasObj
		cellReached = func(i int) bool { return live.cells[i>>6]&(1<<(i&63)) != 0 }
		defer v.gc.scratch.keep(&live)
	}

	// Encode root value tables, reachable cells, and suspended async coroutines.
	consts := encodeSnapVals(v.Consts)
	globals := encodeSnapVals(v.Globals)
	gKeys := make([]Atom, 0, len(v.GlobalMap))
	gVals := make([]snapValue, 0, len(v.GlobalMap))
	for k, val := range v.GlobalMap {
		gKeys = append(gKeys, k)
		gVals = append(gVals, encodeSnapVal(val))
	}
	cells := make([]snapValue, len(v.Cells))
	for i, c := range v.Cells {
		if cellReached(i) {
			cells[i] = encodeSnapVal(c)
		}
	}
	coroutines := encodeSnapCoroutines(v.Coroutines, protoIndex)

	// Encode every reachable heap object and the kept strings.
	pairs := make(map[*bool]int)
	objs := make([]snapObj, v.Heap.Len())
	for i := range objs {
		id := Id(i)
		if !reached(id) {
			objs[i] = snapObj{Proto: NoID, Kind: ObjOrdinary}
			continue
		}
		objs[i] = v.encodeSnapObj(id, protoIndex, pairs, reached)
	}
	strs := encodeSnapStrings(&v.Atoms, keep)

	// Assemble the snapshot record.
	snap := vmSnapshot{
		Strs:           strs,
		AtomStrs:       v.Atoms.AtomStrs,
		Symbols:        slices.Sorted(maps.Keys(v.Atoms.dynSym)),
		SharedSymbols:  slices.Sorted(maps.Keys(v.Atoms.symKey)),
		Names:          v.Names,
		Consts:         consts,
		Protos:         protos,
		Sources:        sources,
		Templates:      v.templates,
		GlobalNames:    v.GlobalNames,
		Globals:        globals,
		GlobalKeys:     gKeys,
		GlobalVals:     gVals,
		GlobalObj:      v.GlobalObj,
		Cells:          cells,
		Realm:          v.Realm,
		Coroutines:     coroutines,
		FreeCoroutines: slices.Clone(v.freeCoroutines),
		Objs:           objs,
	}

	// Encode the magic bytes, format version, and build identity length.
	build := snapshotBuild()
	var hdr [14]byte
	copy(hdr[:8], snapshotMagic[:])
	binary.LittleEndian.PutUint32(hdr[8:12], snapshotVersion)
	binary.LittleEndian.PutUint16(hdr[12:14], uint16(len(build)))

	// Write the header and build identity, then the gob-encoded snapshot.
	var buf bytes.Buffer
	buf.Grow(len(hdr) + len(build) + 4096)
	buf.Write(hdr[:])
	buf.WriteString(build)
	if err := gob.NewEncoder(&buf).Encode(&snap); err != nil {
		return nil, fmt.Errorf("encode vm snapshot: %w", err)
	}
	return buf.Bytes(), nil
}

// encodeSnapProto copies one FuncProto into a snapProto.
func encodeSnapProto(fp *FuncProto, srcIndex map[*string]uint32, sources *[]string) snapProto {
	sp := snapProto{
		Name:      fp.Name,
		Params:    fp.Params,
		Length:    fp.Length,
		Locals:    fp.Locals,
		Code:      fp.Code,
		Captures:  fp.Captures,
		ICLen:     uint32(len(fp.ICSlots)),
		IsAsync:   fp.IsAsync,
		IsGen:     fp.IsGen,
		IsArrow:   fp.IsArrow,
		IsCtor:    fp.IsCtor,
		IsDerived: fp.IsDerived,
		NoExtra:   fp.NoExtra,
		Source:    fp.Source,
		Span:      fp.Span,
		Callees:   fp.Callees,
		Pos:       fp.Pos,
		Sites:     fp.Sites,
		IsEntry:   fp.IsEntry,
		Implicit:  fp.Implicit,
		Abandoned: fp.Abandoned,
	}
	if fp.Src != nil {
		sp.Src = sourceIndex(fp.Src, srcIndex, sources)
	}
	return sp
}

// encodeSnapCoroutines encodes the VM's coroutine table.
func encodeSnapCoroutines(cos []Coroutine, protoIndex map[*FuncProto]int) []snapCoroutine {
	if len(cos) == 0 {
		return nil
	}
	out := make([]snapCoroutine, len(cos))
	for i, co := range cos {
		out[i] = snapCoroutine{
			Saved:   encodeSnapSavedFrame(co.Saved, protoIndex),
			Promise: co.Promise,
		}
	}
	return out
}

// encodeSnapObj encodes heap object id into a snapObj.
func (v *Vm) encodeSnapObj(id Id, protoIndex map[*FuncProto]int, pairs map[*bool]int, reached func(Id) bool) snapObj {
	// Copy base header, own properties, and array items; a ruined dead slot
	// has no live payload and saves as an empty ordinary slot.
	o := v.Heap.Get(id)
	if _, ruined := o.Payload.(*freedSlot); ruined {
		return snapObj{Proto: NoID, Kind: ObjOrdinary}
	}
	so := snapObj{
		Proto:   o.Proto,
		Kind:    o.Kind,
		Flags:   o.Flags,
		Proxy:   o.Proxy(),
		Failure: o.Failure(),
		Storage: o.Storage(),
		Bytes:   o.Bytes(),
		Items:   encodeSnapVals(o.Items),
	}
	if len(o.Props.List) > 0 {
		so.Props = v.encodeSnapProps(o.Props.List)
	}

	// Encode callable, promise, BigInt, date, regexp, table, and weak payloads.
	v.encodeSnapCorePayloads(o, &so, protoIndex, pairs, reached)

	// Encode generator, iterator, decoder, namespace, and host payloads.
	v.encodeSnapExtendedPayloads(o, &so, protoIndex)
	return so
}

// encodeSnapProps encodes an object's property table with accessors.
func (v *Vm) encodeSnapProps(list []Prop) []snapProp {
	out := make([]snapProp, len(list))
	for j, p := range list {
		sp := snapProp{
			Key:   p.Key,
			Value: encodeSnapVal(p.Value),
			Flags: p.Flags,
		}
		if g := v.Heap.Getter(&p); g != nil {
			sp.HasGetter = true
			sp.Getter = encodeSnapVal(*g)
		}
		if st := v.Heap.Setter(&p); st != nil {
			sp.HasSetter = true
			sp.Setter = encodeSnapVal(*st)
		}
		out[j] = sp
	}
	return out
}

// encodeSnapCorePayloads encodes closure, native, bound, promise, BigInt,
// Date, RegExp, collection table, WeakRef, and FinalizationRegistry payloads.
func (v *Vm) encodeSnapCorePayloads(o *Obj, so *snapObj, protoIndex map[*FuncProto]int, pairs map[*bool]int, reached func(Id) bool) {
	// Encode callable payloads.
	if c := o.Closure(); c != nil {
		idx := -1
		if pIdx, ok := protoIndex[c.Proto]; ok {
			idx = pIdx
		}
		so.Closure = &snapClosure{
			ProtoIdx: idx,
			Upvals:   c.Upvals,
			Home:     c.Home,
			This:     encodeSnapVal(c.This),
			Fields:   encodeSnapVal(c.Fields),
		}
	}
	if n := o.Native(); n != nil {
		so.Native = &snapNative{
			Name:     n.Name,
			Length:   n.Length,
			Data:     encodeSnapVal(n.Data),
			Resolver: n.Resolver,
		}
		if settled := n.Settled; settled != nil {
			if pairs[settled] == 0 {
				pairs[settled] = len(pairs) + 1
			}
			so.Native.Pair, so.Native.Settled = pairs[settled], *settled
		}
	}
	if b := o.Bound(); b != nil {
		so.Bound = &snapBound{
			Target: encodeSnapVal(b.Target),
			This:   encodeSnapVal(b.This),
			Args:   encodeSnapVals(b.Args),
		}
	}

	// Encode promise status, value, reactions, and creation site.
	if p := o.Promise(); p != nil {
		sp := &snapPromise{
			Status:  p.Status,
			Value:   encodeSnapVal(p.Value),
			Handled: p.Handled,
		}
		if len(p.Reactions) > 0 {
			sp.Reactions = make([]snapReaction, len(p.Reactions))
			for j, r := range p.Reactions {
				sp.Reactions[j] = encodeSnapReaction(r)
			}
		}
		if site := p.Site; site.Func != nil {
			if idx, ok := protoIndex[site.Func]; ok {
				sp.SiteProto, sp.SiteOffset = idx+1, site.Offset
			}
		}
		so.Promise = sp
	}

	// Encode BigInt, Date, RegExp, collection table, WeakRef, and FinalizationRegistry.
	if o.BigInt() != nil {
		so.BigInt = o.BigInt().String()
	}
	if d, ok := o.Data().(*DateData); ok && o.Kind == ObjDate {
		so.Date = d.Time
	}
	if re, ok := o.Data().(RegExpSnapshotted); ok {
		src, flags, lastIdx := re.JSRegExpSnapshot()
		so.RegExp = &snapRegExp{Source: src, Flags: flags, LastIndex: lastIdx}
	}
	if tbl := o.Table(); tbl != nil && tbl.Live > 0 {
		so.Table = make([]snapMapEntry, 0, tbl.Live)
		for _, e := range tbl.LiveEntries() {
			so.Table = append(so.Table, snapMapEntry{
				Key: encodeSnapVal(e.Key),
				Val: encodeSnapVal(e.Val),
			})
		}
	} else if wtbl := o.WeakTable(); wtbl != nil && wtbl.Len() > 0 {
		so.Table = make([]snapMapEntry, 0, wtbl.Len())
		for i := range wtbl.slots {
			e := &wtbl.slots[i]
			if e.keyPlusOne == 0 {
				continue
			}
			keyID := Id(e.keyPlusOne - 1)
			if !reached(keyID) {
				continue
			}
			so.Table = append(so.Table, snapMapEntry{
				Key: encodeSnapVal(ObjValue(keyID)),
				Val: encodeSnapVal(e.val),
			})
		}
	}
	if d := o.WeakRef(); d != nil {
		so.WeakRef = &snapWeakRef{Target: NoID}
		if d.Target != NoID && reached(d.Target) {
			so.WeakRef.Target = d.Target
		}
	}
	if d := o.Finalization(); d != nil {
		so.Finalization = encodeSnapFinalization(d)
	}
}

// encodeSnapExtendedPayloads encodes generator, async generator, iterator,
// asyncFromSync, decoder, namespace, and HostSnapshotted payloads.
func (v *Vm) encodeSnapExtendedPayloads(o *Obj, so *snapObj, protoIndex map[*FuncProto]int) {
	// Encode synchronous and asynchronous generators.
	if g := o.Gen(); g != nil {
		so.Gen = &snapGen{
			Status: g.Status,
			Saved:  encodeSnapSavedFrame(g.Saved, protoIndex),
		}
	}
	if ag := o.AsyncGen(); ag != nil {
		q := make([]snapAsyncGenRequest, len(ag.Queue))
		for j, req := range ag.Queue {
			q[j] = snapAsyncGenRequest{Kind: req.Kind, Value: encodeSnapVal(req.Value), Promise: req.Promise}
		}
		so.AsyncGen = &snapAsyncGen{
			State: snapGen{Status: ag.State.Status, Saved: encodeSnapSavedFrame(ag.State.Saved, protoIndex)},
			Phase: ag.Phase,
			Queue: q,
			Answer: snapAsyncAnswer{
				Value: encodeSnapVal(ag.Answer.Outcome.Value),
				Err:   encodeSnapVal(ag.Answer.Outcome.Err),
				IsErr: ag.Answer.Outcome.IsErr,
				Done:  ag.Answer.Done,
				Set:   ag.Answer.Set,
			},
		}
	}

	// Encode Map/Set iterators (remapping cursor against compacted live entries)
	// and live exotic iterators.
	if mi := o.MapIter(); mi != nil {
		smi := &snapMapIter{Target: mi.Target, Kind: mi.Kind}
		if mi.Pos == mapIterDone || mi.Target == NoID {
			smi.Done = true
		} else if tbl := v.Heap.Get(mi.Target).Table(); tbl == nil {
			smi.Done = true
		} else {
			smi.Pos = tbl.liveIndexBefore(mi.Pos)
		}
		so.MapIter = smi
	}
	if ei := o.Exotic(); ei != nil {
		sei := &snapExoticIter{Target: ei.Target, Kind: ei.Kind, Str: ei.Str}
		if ei.Pos == exoticExhausted {
			sei.Done = true
		} else {
			sei.Pos = ei.Pos
		}
		so.ExoticIter = sei
	}

	// Encode AsyncFromSync, TextDecoder, Namespace, and HostSnapshotted payloads.
	if afs, ok := o.Data().(*asyncFromSync); ok {
		so.AsyncFromSync = &snapAsyncFromSync{Sync: afs.sync, Next: encodeSnapVal(afs.next)}
	}
	if dec := o.Decoder(); dec != nil {
		cp := *dec
		cp.Queued = slices.Clone(dec.Queued)
		so.Decoder = &cp
	}
	if ns := o.Ns(); ns != nil {
		cp := *ns
		so.Namespace = &cp
	}
	if hs, ok := o.Data().(HostSnapshotted); ok {
		so.Host = encodeSnapHost(hs.JSHostSnapshot())
	}
}

// parseSnapshotHeader verifies the snapshot magic, version, and build identity
// and returns the byte offset where the gob payload begins.
func parseSnapshotHeader(data []byte) (int, error) {
	// Reject data that lacks the snapshot magic.
	if len(data) < 12 || !bytes.Equal(data[:8], snapshotMagic[:]) {
		return 0, errInvalidSnapshotHeader
	}

	// Reject another format version, then check header length without overflow.
	if ver := binary.LittleEndian.Uint32(data[8:12]); ver != snapshotVersion {
		return 0, fmt.Errorf("%w: format version %d, want %d", ErrSnapshotIncompatible, ver, snapshotVersion)
	}
	if len(data) < 14 {
		return 0, errInvalidSnapshotHeader
	}
	buildLen := uint64(binary.LittleEndian.Uint16(data[12:14]))
	if buildLen > uint64(len(data)-14) {
		return 0, errInvalidSnapshotHeader
	}

	// Match the writing build identity.
	end := 14 + int(buildLen)
	wantBuild := snapshotBuild()
	if len(data[14:end]) != len(wantBuild) || string(data[14:end]) != wantBuild {
		return 0, fmt.Errorf("%w: written by %q, running %q", ErrSnapshotIncompatible, string(data[14:end]), wantBuild)
	}
	return end, nil
}

// RestoreSnapshot replaces v's heap, strings, prototypes, cells, coroutines,
// and globals from a blob produced by SaveSnapshot, rebinding native functions
// from hostNatives and v's pre-installed built-in native functions. A blob of
// another format version or isojs build fails with ErrSnapshotIncompatible,
// and a corrupt blob fails with ErrSnapshotCorrupt, leaving v unchanged.
func (v *Vm) RestoreSnapshot(data []byte, hostNatives map[string]NativeFn) error {
	// Verify header and decode the gob payload into a staging snapshot.
	end, err := parseSnapshotHeader(data)
	if err != nil {
		return err
	}
	var snap vmSnapshot
	if err := gob.NewDecoder(bytes.NewReader(data[end:])).Decode(&snap); err != nil {
		return fmt.Errorf("decode vm snapshot: %w", err)
	}

	// Decode the string table and validate every reference and restore budget
	// before flattening any string or mutating v.
	st := Strings{
		AtomStrs: slices.Clone(snap.AtomStrs),
		Interned: make(map[string]Atom, len(snap.AtomStrs)),
	}
	if err := snap.Strs.decode(&st); err != nil {
		return err
	}
	if err := snap.validate(&st, v.hostRestorers); err != nil {
		return err
	}

	// Intern symbols and atoms within the pre-verified flattening budget.
	for _, a := range snap.Symbols {
		st.markSymbol(a)
	}
	for a, sid := range st.AtomStrs {
		if !st.IsSymbol(Atom(a)) {
			text := st.Get(sid)
			st.Interned[text] = Atom(a)
			st.noteAtom(Atom(a), text)
		}
	}
	for _, a := range snap.SharedSymbols {
		st.shareSymbol(st.Get(st.AtomStrs[a]), a)
	}

	// Rebuild prototypes and heap objects into local buffers so any restorer
	// error still leaves v untouched.
	protos := decodeSnapProtos(&snap)
	objs, tmpHeap, accKeys, hasProxy, err := v.decodeSnapObjs(&snap, protos, hostNatives)
	if err != nil {
		return err
	}

	// Commit the validated state atomically to v.
	v.commitRestoredSnapshot(&snap, st, protos, objs, &tmpHeap, accKeys, hasProxy)
	return nil
}

// decodeSnapProtos reconstructs every FuncProto from a validated vmSnapshot.
func decodeSnapProtos(snap *vmSnapshot) []*FuncProto {
	// Share each source text pointer across all prototypes from that source.
	srcs := make([]*string, len(snap.Sources))
	for i := range snap.Sources {
		srcs[i] = &snap.Sources[i]
	}

	// Build each FuncProto, its empty IC slots, and its classified body shape.
	protos := make([]*FuncProto, len(snap.Protos))
	for i, sp := range snap.Protos {
		fp := &FuncProto{
			Name:      sp.Name,
			Params:    sp.Params,
			Length:    sp.Length,
			Locals:    sp.Locals,
			Code:      sp.Code,
			Captures:  sp.Captures,
			IsAsync:   sp.IsAsync,
			IsGen:     sp.IsGen,
			IsArrow:   sp.IsArrow,
			IsCtor:    sp.IsCtor,
			IsDerived: sp.IsDerived,
			NoExtra:   sp.NoExtra,
			Source:    sp.Source,
			Span:      sp.Span,
			Callees:   sp.Callees,
			Pos:       sp.Pos,
			Sites:     sp.Sites,
			IsEntry:   sp.IsEntry,
			Implicit:  sp.Implicit,
			Abandoned: sp.Abandoned,
		}
		if sp.Src > 0 {
			fp.Src = srcs[sp.Src-1]
		}
		if sp.ICLen > 0 {
			fp.ICSlots = make([]ICSlot, sp.ICLen)
		}
		fp.classifyBody()
		protos[i] = fp
	}
	return protos
}

// decodeSnapObjs rebuilds all heap objects into a staging slice without
// mutating v, returning any RegExp or host payload restoration error.
func (v *Vm) decodeSnapObjs(snap *vmSnapshot, protos []*FuncProto, hostNatives map[string]NativeFn) ([]Obj, Heap, []Atom, bool, error) {
	// Snapshot existing built-in native functions by Id and Name before replacing Heap.
	builtinByID := make(map[Id]nativeImpl, 128)
	builtinByName := make(map[string]nativeImpl, 128)
	funcProto := v.Realm.FunctionProto
	for i := range v.Heap.Len() {
		if o := v.Heap.Get(Id(i)); o.Kind == ObjNative {
			if n := o.Native(); n != nil && (n.Fn != nil || n.Host != nil) {
				impl := nativeImpl{name: n.Name, fn: n.Fn, host: n.Host, fast: n.Fast, borrows: n.BorrowsArgs}
				builtinByID[Id(i)] = impl
				if n.Name != "" {
					if _, exists := builtinByName[n.Name]; !exists {
						builtinByName[n.Name] = impl
					}
				}
			}
		}
	}

	// Reconstruct each object into objs, recording accessors in tmpHeap.
	var tmpHeap Heap
	var accKeys []Atom
	var hasProxy bool
	pairs := make(map[int]*bool)
	objs := make([]Obj, len(snap.Objs))
	for i := range snap.Objs {
		o, proxied, err := v.decodeSnapObj(i, &snap.Objs[i], protos, hostNatives, builtinByID, builtinByName, funcProto, pairs, &tmpHeap, &accKeys)
		if err != nil {
			return nil, Heap{}, nil, false, err
		}
		if proxied {
			hasProxy = true
		}
		objs[i] = o
	}
	return objs, tmpHeap, accKeys, hasProxy, nil
}

// decodeSnapObj reconstructs one heap object from a validated snapObj.
func (v *Vm) decodeSnapObj(
	i int,
	so *snapObj,
	protos []*FuncProto,
	hostNatives map[string]NativeFn,
	builtinByID map[Id]nativeImpl,
	builtinByName map[string]nativeImpl,
	funcProto Id,
	pairs map[int]*bool,
	tmpHeap *Heap,
	accKeys *[]Atom,
) (Obj, bool, error) {
	// Rebuild base fields, properties, accessors, and items.
	o := Obj{Proto: so.Proto, Kind: so.Kind, Flags: so.Flags, Items: decodeSnapVals(so.Items)}
	o.SetFailure(so.Failure)
	if so.Kind == ObjStorage {
		if so.Storage == nil {
			o.SetStorage([]byte{})
		} else {
			o.SetStorage(slices.Clone(so.Storage))
		}
	}
	if so.Bytes != nil {
		cp := *so.Bytes
		cp.buf = nil
		o.SetBytes(&cp)
	}
	for _, sp := range so.Props {
		o.Props.Set(sp.Key, decodeSnapVal(sp.Value), sp.Flags)
		if sp.HasGetter || sp.HasSetter {
			if p, ok := o.Props.Get(sp.Key); ok {
				var gv, sv *Value
				if sp.HasGetter {
					g := decodeSnapVal(sp.Getter)
					gv = &g
				}
				if sp.HasSetter {
					st := decodeSnapVal(sp.Setter)
					sv = &st
				}
				tmpHeap.SetAccessor(p, gv, sv)
				*accKeys = append(*accKeys, sp.Key)
			}
		}
	}

	// Rebuild callable, proxy, promise, BigInt, collection, and weak payloads.
	proxied := decodeSnapCorePayloads(i, so, &o, protos, hostNatives, builtinByID, builtinByName, funcProto, pairs)

	// Rebuild Date, RegExp, generator, iterator, decoder, namespace, and host payloads.
	if err := v.decodeSnapExtendedPayloads(so, &o, protos); err != nil {
		return Obj{}, false, err
	}
	return o, proxied, nil
}

// decodeSnapCorePayloads populates closure, native, bound, proxy, promise,
// BigInt, table, WeakRef, and FinalizationRegistry payloads on o.
func decodeSnapCorePayloads(
	i int,
	so *snapObj,
	o *Obj,
	protos []*FuncProto,
	hostNatives map[string]NativeFn,
	builtinByID map[Id]nativeImpl,
	builtinByName map[string]nativeImpl,
	funcProto Id,
	pairs map[int]*bool,
) bool {
	// Restore ClosureData, NativeData, and BoundData.
	if c := so.Closure; c != nil {
		o.SetClosure(&ClosureData{
			Proto:  protos[c.ProtoIdx],
			Upvals: slices.Clone(c.Upvals),
			Home:   c.Home,
			This:   decodeSnapVal(c.This),
			Fields: decodeSnapVal(c.Fields),
		})
	}
	if n := so.Native; n != nil {
		o.SetNative(rebindSnapNative(i, n, hostNatives, builtinByID, builtinByName, funcProto, pairs))
	}
	if b := so.Bound; b != nil {
		o.SetBound(&BoundData{
			Target: decodeSnapVal(b.Target),
			This:   decodeSnapVal(b.This),
			Args:   decodeSnapVals(b.Args),
		})
	}

	// Restore Proxy, Promise (including pending reactions), and BigInt.
	proxied := false
	if so.Proxy != nil {
		cp := *so.Proxy
		o.Payload = &cp
		proxied = true
	}
	if p := so.Promise; p != nil {
		pd := &PromiseData{
			Status:  p.Status,
			Value:   decodeSnapVal(p.Value),
			Handled: p.Handled,
		}
		if len(p.Reactions) > 0 {
			pd.Reactions = make([]Reaction, len(p.Reactions))
			for j, r := range p.Reactions {
				pd.Reactions[j] = decodeSnapReaction(r)
			}
		}
		if p.SiteProto > 0 {
			pd.Site = CallSite{Func: protos[p.SiteProto-1], Offset: p.SiteOffset}
		}
		o.SetPromise(pd)
	}
	if so.BigInt != "" {
		bi, _ := new(big.Int).SetString(so.BigInt, 10)
		o.SetBigInt(bi)
	}

	// Restore collection shell, WeakRef, and FinalizationRegistry.
	if so.Kind == ObjMap || so.Kind == ObjSet {
		o.SetTable(NewOrderedMap())
	} else if so.Kind == ObjWeakMap || so.Kind == ObjWeakSet {
		o.SetWeakTable(NewWeakTable())
	}
	if so.WeakRef != nil {
		o.Payload = &WeakRefData{Target: so.WeakRef.Target}
	}
	if so.Finalization != nil {
		o.Payload = decodeSnapFinalization(Id(i), so.Finalization)
	}
	return proxied
}

// rebindSnapNative resolves a snapNative back to its host or built-in function.
func rebindSnapNative(
	i int,
	n *snapNative,
	hostNatives map[string]NativeFn,
	builtinByID map[Id]nativeImpl,
	builtinByName map[string]nativeImpl,
	funcProto Id,
	pairs map[int]*bool,
) *NativeData {
	// Resolve host natives, promise resolvers, then built-ins by ID or name.
	var impl nativeImpl
	if hostNatives != nil {
		impl.fn = hostNatives[n.Name]
	}
	if impl.fn == nil {
		impl.host = n.Resolver.host()
	}
	if impl.fn == nil && impl.host == nil {
		held := builtinByID[Id(i)]
		if held.name == n.Name && (held.name != "" || Id(i) == funcProto) {
			impl = held
		}
	}
	if impl.fn == nil && impl.host == nil {
		impl = builtinByName[n.Name]
	}
	if impl.fn == nil && impl.host == nil {
		impl.fn = lostNativeFn
	}

	// Share one settled flag across each resolver pair.
	var settled *bool
	if n.Resolver != ResolverNone {
		settled = pairs[n.Pair]
		if settled == nil {
			settled = new(bool)
			*settled = n.Settled
			pairs[n.Pair] = settled
		}
	}
	return &NativeData{
		Name:        n.Name,
		Length:      n.Length,
		Fn:          impl.fn,
		Host:        impl.host,
		Data:        decodeSnapVal(n.Data),
		BorrowsArgs: impl.borrows || n.Resolver != ResolverNone,
		Fast:        impl.fast,
		Resolver:    n.Resolver,
		Settled:     settled,
	}
}

// decodeSnapExtendedPayloads restores Date, RegExp, generator, async generator,
// iterators, asyncFromSync, decoder, namespace, and host payloads on o.
func (v *Vm) decodeSnapExtendedPayloads(so *snapObj, o *Obj, protos []*FuncProto) error {
	// Restore Date and RegExp payloads.
	if so.Kind == ObjDate {
		o.SetData(&DateData{Time: so.Date})
	}
	if so.RegExp != nil && v.RegExpRestore != nil {
		reData, err := v.RegExpRestore(so.RegExp.Source, so.RegExp.Flags, so.RegExp.LastIndex)
		if err != nil {
			return fmt.Errorf("%w: restore regexp %q/%s: %w", ErrSnapshotCorrupt, so.RegExp.Source, so.RegExp.Flags, err)
		}
		o.SetData(reData)
	}

	// Restore synchronous and asynchronous generator states.
	if g := so.Gen; g != nil {
		o.SetGen(&GenState{Status: g.Status, Saved: decodeSnapSavedFrame(g.Saved, protos)})
	}
	if ag := so.AsyncGen; ag != nil {
		q := make([]AsyncGenRequest, len(ag.Queue))
		for j, req := range ag.Queue {
			q[j] = AsyncGenRequest{Kind: req.Kind, Value: decodeSnapVal(req.Value), Promise: req.Promise}
		}
		o.SetAsyncGen(&AsyncGenState{
			State: GenState{Status: ag.State.Status, Saved: decodeSnapSavedFrame(ag.State.Saved, protos)},
			Phase: ag.Phase,
			Queue: q,
			Answer: AsyncAnswer{
				Outcome: Res{Value: decodeSnapVal(ag.Answer.Value), Err: decodeSnapVal(ag.Answer.Err), IsErr: ag.Answer.IsErr},
				Done:    ag.Answer.Done,
				Set:     ag.Answer.Set,
			},
		})
	}

	// Restore MapIter, ExoticIter, AsyncFromSync, Decoder, and Namespace payloads.
	if mi := so.MapIter; mi != nil {
		pos := mi.Pos
		if mi.Done {
			pos = mapIterDone
		}
		o.SetMapIter(&MapIterData{Target: mi.Target, Pos: pos, Kind: mi.Kind})
	}
	if ei := so.ExoticIter; ei != nil {
		pos := ei.Pos
		if ei.Done {
			pos = exoticExhausted
		}
		o.SetExotic(&ExoticIterData{Target: ei.Target, Pos: pos, Kind: ei.Kind, Str: ei.Str})
	}
	if afs := so.AsyncFromSync; afs != nil {
		o.SetData(&asyncFromSync{sync: afs.Sync, next: decodeSnapVal(afs.Next)})
	}
	if dec := so.Decoder; dec != nil {
		cp := *dec
		cp.Queued = slices.Clone(dec.Queued)
		o.SetDecoder(&cp)
	}
	if ns := so.Namespace; ns != nil {
		cp := *ns
		o.SetNs(&cp)
	}

	// Restore host-owned payloads through the registered restorer.
	if so.Host != nil {
		payload, err := v.hostRestorers[so.Host.Kind](decodeSnapHost(so.Host))
		if err != nil {
			return fmt.Errorf("%w: restore host payload %q: %w", ErrSnapshotCorrupt, so.Host.Kind, err)
		}
		o.SetData(payload)
	}
	return nil
}

// commitRestoredSnapshot installs the validated and decoded snapshot state into v.
func (v *Vm) commitRestoredSnapshot(
	snap *vmSnapshot,
	st Strings,
	protos []*FuncProto,
	objs []Obj,
	tmpHeap *Heap,
	accKeys []Atom,
	hasProxy bool,
) {
	// Replace string table, names, prototypes, and template objects.
	v.Atoms = st
	v.enumKeys, v.forInSpare = enumCache{}, NoID
	v.Names = snap.Names
	v.Protos = protos
	v.templates = snap.Templates
	v.templateObjs = nil
	v.padTemplateObjs()

	// Replace constants and global tables.
	v.Consts = decodeSnapVals(snap.Consts)
	v.GlobalNames = slices.Clone(snap.GlobalNames)
	v.Globals = decodeSnapVals(snap.Globals)
	v.GlobalMap = make(map[Atom]Value, len(snap.GlobalKeys))
	for i, k := range snap.GlobalKeys {
		v.GlobalMap[k] = decodeSnapVal(snap.GlobalVals[i])
	}

	// Replace GlobalObj, closure cells, realm, and protector flags.
	v.GlobalObj = snap.GlobalObj
	v.globalAt = nil
	v.Cells, v.freeCells = decodeSnapVals(snap.Cells), nil
	v.Realm = snap.Realm
	v.proxied = hasProxy
	if v.walk != walkCleared {
		v.walk = walkUnknown
	}

	// Replace heap objects and accessor tables.
	v.Heap.accs = tmpHeap.accs
	v.Heap.accsKept = len(tmpHeap.accs)
	v.Heap.sharedNatives = nil
	v.Heap.reactionSlab = slab[Reaction]{}
	v.Heap.Reset(objs)

	// Rebuild accessor key bits and restart collection clocks.
	v.accessorKeys = nil
	v.indexAccessors = false
	for _, k := range accKeys {
		v.noteAccessor(k)
	}
	v.restartClocks()

	// Re-intern BigInts and populate Map, Set, WeakMap, and WeakSet tables.
	v.bigints = make(map[string]Id)
	for i := range objs {
		if o := &objs[i]; o.Kind == ObjBigInt && o.BigInt() != nil {
			key := string(v.bigKey(o.BigInt()))
			if _, seen := v.bigints[key]; !seen {
				v.bigints[key] = Id(i)
			}
		}
	}
	for i, so := range snap.Objs {
		obj := v.Heap.Get(Id(i))
		if tbl := obj.Table(); tbl != nil {
			for _, e := range so.Table {
				key := decodeSnapVal(e.Key)
				tbl.Set(v.MapKey(key), key, decodeSnapVal(e.Val))
			}
		} else if wtbl := obj.WeakTable(); wtbl != nil {
			for _, e := range so.Table {
				key := decodeSnapVal(e.Key)
				wtbl.Set(key.Obj(), decodeSnapVal(e.Val))
			}
		}
	}

	// Restore suspended async coroutines.
	v.Coroutines = nil
	if len(snap.Coroutines) > 0 {
		v.Coroutines = make([]Coroutine, len(snap.Coroutines))
		for i, co := range snap.Coroutines {
			v.Coroutines[i] = Coroutine{
				Saved:   decodeSnapSavedFrame(co.Saved, protos),
				Promise: co.Promise,
			}
		}
	}
	v.freeCoroutines = slices.Clone(snap.FreeCoroutines)

	// Drop transient execution stacks, jobs, and host queues from the old run.
	v.Stack = v.Stack[:0]
	v.Frames = v.Frames[:0]
	v.handlers = v.handlers[:0]
	v.Jobs.Reset()
	v.Inbox = nil
	v.pendingThrow, v.pendingExit = Value{}, Exit{}
	v.reads = getterReads{}
	v.Host.Queued, v.Host.ReadyTasks, v.Host.Suggestions = nil, nil, nil

	// Clear fatal errors, outcomes, and suspension flags for the idle VM.
	v.Fatal = nil
	v.Outcome = nil
	v.Suspended = false
	v.SuspendWanted = false
	v.interrupted.Store(false)
}

// nativeImpl is a native function's implementation as a restore carries it
// over from the live heap: Fn, and the HostFn it wraps when it has one, which
// must stay paired so a direct Host call runs the same function as Fn.
type nativeImpl struct {
	// name is the function's NativeData.Name.
	name string
	// fn is the native function callback.
	fn NativeFn
	// host is the host function callback.
	host HostFn
	// fast is the function's NativeData.Fast.
	fast FastFn
	// borrows is the function's NativeData.BorrowsArgs.
	borrows bool
}

// lostNativeFn stands in for a restored function whose code the restoring
// session does not have, such as one a host module made while the saved
// session ran.
func lostNativeFn(m *Vm, _ Value, _ []Value, _ Id) Res {
	return ErrRes(m.Error("This function can't run after its session was restored. Create it again."))
}
