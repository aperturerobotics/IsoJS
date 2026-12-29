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
	"strconv"
	"sync"
)

var snapshotMagic = [8]byte{'I', 'S', 'O', 'J', 'S', 'N', 'A', 'P'}

// IsSnapshot reports whether data begins with the IsoJS binary snapshot header.
func IsSnapshot(data []byte) bool {
	return len(data) >= len(snapshotMagic) && bytes.Equal(data[:len(snapshotMagic)], snapshotMagic[:])
}

// snapshotVersion is the header layout: magic, this version, a uint16 length
// and the writing build's identity, then the gob encoded vmSnapshot.
const snapshotVersion uint32 = 15

// isojsModule is the module whose build a snapshot is bound to.
const isojsModule = "github.com/aperturerobotics/isojs"

// ErrSnapshotIncompatible reports a snapshot that another isojs build wrote.
// A snapshot captures opcode numbers, string table layout, and heap
// encodings, none of which are stable across builds, so a host must start
// from fresh state (or the matching build) instead of restoring it.
var ErrSnapshotIncompatible = errors.New("isojs snapshot was written by another isojs build")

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
	id := isojsModule + " " + mod.Path + "@" + mod.Version + " " + mod.Sum
	if mod == &info.Main {
		for _, set := range info.Settings {
			if set.Key == "vcs.revision" || set.Key == "vcs.modified" {
				id += " " + set.Key + "=" + set.Value
			}
		}
	}
	return id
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
	// Cell is the payload of a global bound to a closure cell.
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

type snapPromise struct {
	// Status is the promise's settlement status.
	Status PromiseStatus
	// Value is the fulfilled value or rejection reason.
	Value snapValue
	// Handled reports whether a rejection handler has been attached.
	Handled bool
	// SiteProto is one more than the index in Protos of the function the
	// promise was made in, or zero when it has no site.
	SiteProto int
	// SiteOffset is the source offset the promise was made at.
	SiteOffset uint32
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
	// Cells holds the captured upvalue cells.
	Cells []snapValue
	// Realm holds the intrinsic prototype ids.
	Realm Realm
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
	case kindBinding:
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
	case kindBinding:
		val.ref = sv.Cell
	}
	return val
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

// checkWeak refuses a WeakRef or FinalizationRegistry without its payload, such
// a payload on another object, and a weak reference outside the heap, which the
// next collection would look up.
func (s *vmSnapshot) checkWeak() error {
	// inHeap reports whether id names an object of the snapshot.
	inHeap := func(id Id) bool { return uint64(id) < uint64(len(s.Objs)) }
	for i := range s.Objs {
		// Each kind has its own payload and no other object has it.
		so := &s.Objs[i]
		if (so.Kind == ObjWeakRef) != (so.WeakRef != nil) {
			return errors.New("invalid isojs snapshot: object " + strconv.Itoa(i) + " does not match its WeakRef data")
		}
		if (so.Kind == ObjFinalization) != (so.Finalization != nil) {
			return errors.New("invalid isojs snapshot: object " + strconv.Itoa(i) + " does not match its FinalizationRegistry data")
		}

		// A WeakRef may have lost its target, and a registration may have no
		// token, but a registration has a target exactly until it is due.
		if w := so.WeakRef; w != nil && w.Target != NoID && !inHeap(w.Target) {
			return errors.New("invalid isojs snapshot: the target of WeakRef " + strconv.Itoa(i) + " is out of range")
		}
		if so.Finalization == nil {
			continue
		}
		for j, c := range so.Finalization.Cells {
			if !inHeap(c.Target) {
				return errors.New("invalid isojs snapshot: target " + strconv.Itoa(j) + " of FinalizationRegistry " + strconv.Itoa(i) + " is out of range")
			}
			if c.Token != NoID && !inHeap(c.Token) {
				return errors.New("invalid isojs snapshot: token " + strconv.Itoa(j) + " of FinalizationRegistry " + strconv.Itoa(i) + " is out of range")
			}
		}
		for j, c := range so.Finalization.Ready {
			if c.Target != NoID {
				return fmt.Errorf("invalid isojs snapshot: due cleanup %d of FinalizationRegistry %d has a target", j, i)
			}
			if c.Token != NoID && !inHeap(c.Token) {
				return fmt.Errorf("invalid isojs snapshot: token of due cleanup %d of FinalizationRegistry %d is out of range", j, i)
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
// compiled prototypes, globals, upvalue cells, realm, and heap objects) into a
// self-contained binary blob suitable for RestoreSnapshot. It marks the heap
// once to leave out the text of strings the program can no longer reach.
func (v *Vm) SaveSnapshot() ([]byte, error) {
	// Index every prototype by pointer for closure encoding and copy its fields,
	// storing each program's source text once.
	protoIndex := make(map[*FuncProto]int, len(v.Protos))
	protos := make([]snapProto, len(v.Protos))
	srcIndex := make(map[*string]uint32)
	var sources []string
	for i, fp := range v.Protos {
		protoIndex[fp] = i
		protos[i] = snapProto{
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
			protos[i].Src = sourceIndex(fp.Src, srcIndex, &sources)
		}
	}

	// Encode the constant pool.
	consts := make([]snapValue, len(v.Consts))
	for i, c := range v.Consts {
		consts[i] = encodeSnapVal(c)
	}

	// Encode the global slots.
	globals := make([]snapValue, len(v.Globals))
	for i, g := range v.Globals {
		globals[i] = encodeSnapVal(g)
	}

	// Encode the global name map as parallel key and value slices.
	gKeys := make([]Atom, 0, len(v.GlobalMap))
	gVals := make([]snapValue, 0, len(v.GlobalMap))
	for k, val := range v.GlobalMap {
		gKeys = append(gKeys, k)
		gVals = append(gVals, encodeSnapVal(val))
	}

	// Encode the captured upvalue cells.
	cells := make([]snapValue, len(v.Cells))
	for i, c := range v.Cells {
		cells[i] = encodeSnapVal(c)
	}

	// Find the strings to encode: those the mark reaches and, as a sweep does,
	// the built-ins' strings. A loop that reads a string as it grows leaves a
	// whole copy per step, and a session can be saved before a collection frees
	// them. The text of an object only a WeakRef names is left out, so the
	// saved WeakRef has lost it. When the mark meets a payload it cannot trace,
	// keep everything.
	keep := func(StrID) bool { return true }
	reached := func(Id) bool { return true }
	if live, err := v.markLive(); err == nil {
		keep = func(id StrID) bool { return id < v.gc.baseStrs || live.hasStr(id) }
		reached = live.hasObj
		defer v.gc.scratch.keep(&live)
	}

	// Encode every heap object with only the payloads its kind uses. Closures
	// point at their prototype's index and Map and Set tables keep only live
	// entries.
	pairs := make(map[*bool]int)
	objs := make([]snapObj, v.Heap.Len())
	for i := range objs {
		o := v.Heap.Get(Id(i))
		so := snapObj{
			Proto:   o.Proto,
			Kind:    o.Kind,
			Flags:   o.Flags,
			Proxy:   o.Proxy(),
			Failure: o.Failure(),
			Storage: o.Storage(),
			Bytes:   o.Bytes(),
		}
		if len(o.Props.List) > 0 {
			so.Props = make([]snapProp, len(o.Props.List))
			for j, p := range o.Props.List {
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
				so.Props[j] = sp
			}
		}
		if len(o.Items) > 0 {
			so.Items = make([]snapValue, len(o.Items))
			for j, it := range o.Items {
				so.Items[j] = encodeSnapVal(it)
			}
		}
		if o.Closure() != nil {
			idx := -1
			if pIdx, ok := protoIndex[o.Closure().Proto]; ok {
				idx = pIdx
			}
			so.Closure = &snapClosure{
				ProtoIdx: idx,
				Upvals:   o.Closure().Upvals,
				Home:     o.Closure().Home,
				This:     encodeSnapVal(o.Closure().This),
				Fields:   encodeSnapVal(o.Closure().Fields),
			}
		}
		if o.Native() != nil {
			so.Native = &snapNative{
				Name:   o.Native().Name,
				Length: o.Native().Length,
				Data:   encodeSnapVal(o.Native().Data),

				Resolver: o.Native().Resolver,
			}
			if settled := o.Native().Settled; settled != nil {
				if pairs[settled] == 0 {
					pairs[settled] = len(pairs) + 1
				}
				so.Native.Pair, so.Native.Settled = pairs[settled], *settled
			}
		}
		if o.Bound() != nil {
			args := make([]snapValue, len(o.Bound().Args))
			for j, a := range o.Bound().Args {
				args[j] = encodeSnapVal(a)
			}
			so.Bound = &snapBound{
				Target: encodeSnapVal(o.Bound().Target),
				This:   encodeSnapVal(o.Bound().This),
				Args:   args,
			}
		}
		if o.Promise() != nil {
			so.Promise = &snapPromise{
				Status:  o.Promise().Status,
				Value:   encodeSnapVal(o.Promise().Value),
				Handled: o.Promise().Handled,
			}
			if site := o.Promise().Site; site.Func != nil {
				if idx, ok := protoIndex[site.Func]; ok {
					so.Promise.SiteProto, so.Promise.SiteOffset = idx+1, site.Offset
				}
			}
		}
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
		if o.Table() != nil && o.Table().Live > 0 {
			so.Table = make([]snapMapEntry, 0, o.Table().Live)
			for _, e := range o.Table().LiveEntries() {
				so.Table = append(so.Table, snapMapEntry{
					Key: encodeSnapVal(e.Key),
					Val: encodeSnapVal(e.Val),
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
		objs[i] = so
	}
	strs := encodeSnapStrings(&v.Atoms, keep)

	// Assemble the snapshot from the encoded parts and the VM's tables.
	snap := vmSnapshot{
		Strs:          strs,
		AtomStrs:      v.Atoms.AtomStrs,
		Symbols:       slices.Sorted(maps.Keys(v.Atoms.dynSym)),
		SharedSymbols: slices.Sorted(maps.Keys(v.Atoms.symKey)),
		Names:         v.Names,
		Consts:        consts,
		Protos:        protos,
		Sources:       sources,
		Templates:     v.templates,
		GlobalNames:   v.GlobalNames,
		Globals:       globals,
		GlobalKeys:    gKeys,
		GlobalVals:    gVals,
		Cells:         cells,
		Realm:         v.Realm,
		Objs:          objs,
	}

	// Encode the magic bytes, format version, and build identity length.
	build := snapshotBuild()
	var hdr [14]byte
	copy(hdr[:8], snapshotMagic[:])
	binary.LittleEndian.PutUint32(hdr[8:12], snapshotVersion)
	binary.LittleEndian.PutUint16(hdr[12:14], uint16(len(build)))

	// Write the header and build identity, then the gob encoded snapshot.
	var buf bytes.Buffer
	buf.Grow(len(hdr) + len(build) + 4096)
	buf.Write(hdr[:])
	buf.WriteString(build)
	if err := gob.NewEncoder(&buf).Encode(&snap); err != nil {
		return nil, fmt.Errorf("encode vm snapshot: %w", err)
	}
	return buf.Bytes(), nil
}

// RestoreSnapshot replaces v's heap, strings, prototypes, cells, and globals
// from a blob produced by SaveSnapshot, rebinding native functions from
// hostNatives and v's pre-installed built-in native functions. A blob of
// another format version or isojs build fails with ErrSnapshotIncompatible
// and leaves v unchanged.
func (v *Vm) RestoreSnapshot(data []byte, hostNatives map[string]NativeFn) error {
	// Reject data that lacks the snapshot magic.
	if len(data) < 12 || !bytes.Equal(data[:8], snapshotMagic[:]) {
		return errInvalidSnapshotHeader
	}

	// Reject another format version, then another build.
	if ver := binary.LittleEndian.Uint32(data[8:12]); ver != snapshotVersion {
		return fmt.Errorf("%w: format version %d, want %d", ErrSnapshotIncompatible, ver, snapshotVersion)
	}
	if len(data) < 14 || len(data) < 14+int(binary.LittleEndian.Uint16(data[12:14])) {
		return errInvalidSnapshotHeader
	}
	end := 14 + int(binary.LittleEndian.Uint16(data[12:14]))
	wantBuild := snapshotBuild()
	if len(data[14:end]) != len(wantBuild) || string(data[14:end]) != wantBuild {
		return fmt.Errorf("%w: written by %q, running %q", ErrSnapshotIncompatible, string(data[14:end]), wantBuild)
	}

	// Decode the gob payload that follows the header.
	var snap vmSnapshot
	if err := gob.NewDecoder(bytes.NewReader(data[end:])).Decode(&snap); err != nil {
		return fmt.Errorf("decode vm snapshot: %w", err)
	}
	if err := snap.checkWeak(); err != nil {
		return err
	}

	// Capture existing built-in native functions by Id and Name before replacing Heap.
	builtinByID := make(map[Id]nativeImpl, 128)
	builtinByName := make(map[string]nativeImpl, 128)
	funcProto := v.Realm.FunctionProto
	pairs := make(map[int]*bool)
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

	// Rebuild Strings & Atoms.
	st := Strings{
		AtomStrs: append([]StrID(nil), snap.AtomStrs...),
		Interned: make(map[string]Atom, len(snap.AtomStrs)),
	}
	if err := snap.Strs.decode(&st); err != nil {
		return err
	}
	if len(snap.GlobalKeys) != len(snap.GlobalVals) {
		return errors.New("invalid isojs snapshot: " + strconv.Itoa(len(snap.GlobalKeys)) + " global names have " + strconv.Itoa(len(snap.GlobalVals)) + " values")
	}

	// Mark the program's symbols first, since a symbol's description is not a
	// property name and must not take the place of one.
	for _, a := range snap.Symbols {
		st.markSymbol(a)
	}
	for a, sid := range st.AtomStrs {
		if uint(sid) >= uint(st.Len()) {
			return errors.New("invalid isojs snapshot: atom " + strconv.Itoa(a) + " is out of range")
		}
		if !st.IsSymbol(Atom(a)) {
			text := st.Get(sid)
			st.Interned[text] = Atom(a)
			st.noteAtom(Atom(a), text)
		}
	}
	for _, a := range snap.SharedSymbols {
		if uint(a) >= uint(len(st.AtomStrs)) {
			return errors.New("invalid isojs snapshot: symbol " + strconv.FormatUint(uint64(a), 10) + " is out of range")
		}
		st.shareSymbol(st.Get(st.AtomStrs[a]), a)
	}
	v.Atoms = st
	v.enumKeys, v.forInSpare = enumCache{}, NoID
	v.Names = snap.Names

	// Rebuild Protos; prototypes of one program again share its text.
	srcs := make([]*string, len(snap.Sources))
	for i := range snap.Sources {
		srcs[i] = &snap.Sources[i]
	}
	v.Protos = make([]*FuncProto, len(snap.Protos))
	for i, sp := range snap.Protos {
		v.Protos[i] = &FuncProto{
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
		if sp.Src > 0 && int(sp.Src) <= len(srcs) {
			v.Protos[i].Src = srcs[sp.Src-1]
		}
		if sp.ICLen > 0 {
			v.Protos[i].ICSlots = make([]ICSlot, sp.ICLen)
		}
		v.Protos[i].classifyBody()
	}
	v.templates = snap.Templates
	v.templateObjs = nil
	v.padTemplateObjs()

	// Rebuild the constant pool.
	v.Consts = make([]Value, len(snap.Consts))
	for i, c := range snap.Consts {
		v.Consts[i] = decodeSnapVal(c)
	}

	// Rebuild the global name list and the global slots.
	v.GlobalNames = append([]Atom(nil), snap.GlobalNames...)
	v.Globals = make([]Value, len(snap.Globals))
	for i, g := range snap.Globals {
		v.Globals[i] = decodeSnapVal(g)
	}

	// Rebuild the global map from its parallel key and value slices.
	v.GlobalMap = make(map[Atom]Value, len(snap.GlobalKeys))
	for i, k := range snap.GlobalKeys {
		v.GlobalMap[k] = decodeSnapVal(snap.GlobalVals[i])
	}

	// Rebuild the cells and take the intrinsic prototype ids as they are.
	v.Cells, v.freeCells = make([]Value, len(snap.Cells)), nil
	for i, c := range snap.Cells {
		v.Cells[i] = decodeSnapVal(c)
	}
	v.Realm = snap.Realm

	// The restored heap holds other prototypes and slots than the ones an
	// exact protector checked, so it reads them again; a flag the snapshot
	// kept on a prototype only sends that object's writes the general way.
	if v.walk != walkCleared {
		v.walk = walkUnknown
	}

	// Rebuild Heap objects.
	objs := make([]Obj, len(snap.Objs))
	for i, so := range snap.Objs {
		o := Obj{
			Proto: so.Proto,
			Kind:  so.Kind,
			Flags: so.Flags,
		}
		o.SetFailure(so.Failure)
		o.SetStorage(so.Storage)
		o.SetBytes(so.Bytes)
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
					v.Heap.SetAccessor(p, gv, sv)
					v.noteAccessor(sp.Key)
				}
			}
		}
		if len(so.Items) > 0 {
			o.Items = make([]Value, len(so.Items))
			for j, it := range so.Items {
				o.Items[j] = decodeSnapVal(it)
			}
		}
		if so.Closure != nil {
			var fp *FuncProto
			if so.Closure.ProtoIdx >= 0 && so.Closure.ProtoIdx < len(v.Protos) {
				fp = v.Protos[so.Closure.ProtoIdx]
			}
			o.SetClosure(&ClosureData{
				Proto:  fp,
				Upvals: so.Closure.Upvals,
				Home:   so.Closure.Home,
				This:   decodeSnapVal(so.Closure.This),
				Fields: decodeSnapVal(so.Closure.Fields),
			})
		}
		if so.Native != nil {
			var impl nativeImpl
			if hostNatives != nil {
				impl.fn = hostNatives[so.Native.Name]
			}
			if impl.fn == nil {
				impl.host = so.Native.Resolver.host()
			}
			if impl.fn == nil && impl.host == nil {
				// A slot may hold another function now, so its name has to agree.
				// Function.prototype is the only built-in without a name.
				held := builtinByID[Id(i)]
				if held.name == so.Native.Name && (held.name != "" || Id(i) == funcProto) {
					impl = held
				}
			}
			if impl.fn == nil && impl.host == nil {
				impl = builtinByName[so.Native.Name]
			}
			if impl.fn == nil && impl.host == nil {
				impl.fn = lostNativeFn
			}

			// The functions of a resolver pair share one settled flag.
			var settled *bool
			if so.Native.Resolver != ResolverNone {
				settled = pairs[so.Native.Pair]
				if settled == nil {
					settled = new(bool)
					*settled = so.Native.Settled
					pairs[so.Native.Pair] = settled
				}
			}
			o.SetNative(&NativeData{
				Name:   so.Native.Name,
				Length: so.Native.Length,
				Fn:     impl.fn,
				Host:   impl.host,
				Data:   decodeSnapVal(so.Native.Data),

				BorrowsArgs: impl.borrows,
				Fast:        impl.fast,
				Resolver:    so.Native.Resolver,
				Settled:     settled,
			})
		}
		if so.Bound != nil {
			args := make([]Value, len(so.Bound.Args))
			for j, a := range so.Bound.Args {
				args[j] = decodeSnapVal(a)
			}
			o.SetBound(&BoundData{
				Target: decodeSnapVal(so.Bound.Target),
				This:   decodeSnapVal(so.Bound.This),
				Args:   args,
			})
		}
		if so.Proxy != nil {
			o.Payload = so.Proxy
			v.proxied = true
		}
		if so.Promise != nil {
			pd := &PromiseData{
				Status:  so.Promise.Status,
				Value:   decodeSnapVal(so.Promise.Value),
				Handled: so.Promise.Handled,
			}
			if i := so.Promise.SiteProto - 1; i >= 0 && i < len(v.Protos) {
				pd.Site = CallSite{Func: v.Protos[i], Offset: so.Promise.SiteOffset}
			}
			o.SetPromise(pd)
		}
		if so.BigInt != "" {
			if bi, ok := new(big.Int).SetString(so.BigInt, 10); ok {
				o.SetBigInt(bi)
			}
		}
		if so.Kind == ObjDate {
			o.SetData(&DateData{Time: so.Date})
		}
		if so.RegExp != nil && v.RegExpRestore != nil {
			reData, err := v.RegExpRestore(so.RegExp.Source, so.RegExp.Flags, so.RegExp.LastIndex)
			if err != nil {
				return fmt.Errorf("restore regexp %q/%s: %w", so.RegExp.Source, so.RegExp.Flags, err)
			}
			o.SetData(reData)
		}
		if so.Kind == ObjMap || so.Kind == ObjSet || so.Kind == ObjWeakMap || so.Kind == ObjWeakSet {
			o.SetTable(NewOrderedMap())
		}
		if so.WeakRef != nil {
			o.Payload = &WeakRefData{Target: so.WeakRef.Target}
		}
		if so.Finalization != nil {
			o.Payload = decodeSnapFinalization(Id(i), so.Finalization)
		}
		objs[i] = o
	}
	v.Heap.Reset(objs)

	// Restart the collection trigger from the rebuilt arenas: the string
	// clock restarted with the table, so a trigger kept from before the
	// restore would wait for allocations the old clock had counted.
	v.restartClocks()

	// Intern the restored BigInts afresh; ids interned before the restore
	// name other objects now.
	v.bigints = make(map[string]Id)
	for i := range objs {
		if o := &objs[i]; o.Kind == ObjBigInt && o.BigInt() != nil {
			key := string(v.bigKey(o.BigInt()))
			if _, seen := v.bigints[key]; !seen {
				v.bigints[key] = Id(i)
			}
		}
	}

	// Fill the tables of Maps and Sets. A key's hash reads the object of a wide
	// BigInt, so this waits for the restored heap.
	for i, so := range snap.Objs {
		if tbl := v.Heap.Get(Id(i)).Table(); tbl != nil {
			for _, e := range so.Table {
				key := decodeSnapVal(e.Key)
				tbl.Set(v.MapKey(key), key, decodeSnapVal(e.Val))
			}
		}
	}

	// Drop the operand stack, frames, handlers, and queued jobs.
	v.Stack = v.Stack[:0]
	v.Frames = v.Frames[:0]
	v.handlers = v.handlers[:0]
	v.Jobs.Reset()

	// Drop the rest of what the old run held, which names slots of the heap this
	// one replaced: its coroutines, pending results, getter reads and host calls.
	v.Coroutines, v.freeCoroutines = nil, nil
	v.Inbox = nil
	v.pendingThrow, v.pendingExit = Value{}, Exit{}
	v.reads = getterReads{}
	v.Host.Queued, v.Host.ReadyTasks, v.Host.Suggestions = nil, nil, nil

	// Clear any fatal error and outcome and the suspension and interrupt flags,
	// since a restored VM is idle.
	v.Fatal = nil
	v.Outcome = nil
	v.Suspended = false
	v.SuspendWanted = false
	v.interrupted.Store(false)
	return nil
}

// nativeImpl is a native function's implementation as a restore carries it
// over from the live heap: Fn, and the HostFn it wraps when it has one, which
// must stay paired so a direct Host call runs the same function as Fn.
type nativeImpl struct {
	// name is the function's NativeData.Name.
	name string
	fn   NativeFn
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
