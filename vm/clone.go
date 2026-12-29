package vm

import (
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"sync/atomic"
)

// Clone returns a new VM for host and limits whose heap, strings, realm and
// globals are a copy of t's, so a host installs its built-ins once into a
// template and clones it for each session instead of installing them again.
//
// t must be a template: built-ins installed and nothing run, so it has no
// frames, cells, compiled programs, jobs, coroutines or BigInts, and every
// object is ordinary or a native function. Clone panics otherwise. Clone only
// reads t, apart from setting its cloned flag once, so many goroutines may
// clone one template at once, as long as nothing writes to t meanwhile.
//
// The copy shares nothing that either VM writes in place. Every object,
// element list and shape node is copied. Property lists and key indexes stay
// shared copy-on-write via PropTable.shared, and Heap.ownProps copies them
// before any write, in the clone and, once cloned, in t. What else stays
// shared is immutable: string text, sealed string entry chunks, built-in
// interned atom maps, append-only shape edge prefixes, accessor halves
// (SetAccessor replaces them, never writes them), Go functions, and native
// function payloads, which Heap.OwnNative copies before any write, in the
// clone and, once cloned, in t. A host function that captured Go state of its
// own when it was installed still holds that same state in every clone; the
// host must give each clone its own (see console.Rebind).
//
// The clone gets its own run state, random seed, clocks and meters from host
// and limits, as New gives them. Everything t holds is the clone's
// built-ins, which count nothing toward its heap, as SealBuiltins makes
// them for an installed VM.
func (t *Vm) Clone(host RunHost, limits Limits) *Vm {
	// Refuse a VM that has run, then copy its heap before strings so a
	// refused payload leaves the template completely uncloned.
	t.checkTemplate()
	heap := t.Heap.clone()
	v := assemble(host, limits, t.Atoms.clone())
	v.Heap = heap

	// Once cloned, t copies a shared native payload before writing it. Store
	// only once, so concurrent clones of a template keep its cache lines
	// shared.
	if atomic.LoadUint32(&t.Heap.cloned) == 0 {
		atomic.StoreUint32(&t.Heap.cloned, 1)
	}

	// Share the realm, names and one character strings, which never change.
	v.Realm = t.Realm
	v.Names = t.Names
	v.CharStrs = t.CharStrs
	v.CharVals = t.CharVals

	// Copy the globals, and keep the installer's hooks.
	v.GlobalMap = maps.Clone(t.GlobalMap)
	v.GlobalObj = t.GlobalObj
	v.GlobalNames = append([]Atom(nil), t.GlobalNames...)
	v.Globals = append([]Value(nil), t.Globals...)
	v.RegExpFactory, v.RegExpRestore, v.TypedGet, v.TypedSet = t.RegExpFactory, t.RegExpRestore, t.TypedGet, t.TypedSet
	v.hostRestorers = maps.Clone(t.hostRestorers)
	v.BuiltinText = t.BuiltinText

	// The copied heap brings its accessors, and so their keys, with it.
	v.indexAccessors = t.indexAccessors
	v.accessorKeys = slices.Clone(t.accessorKeys)

	// What the template made is the clone's built-ins.
	v.SealBuiltins()
	return v
}

// SealBuiltins marks everything v holds now as its built-ins, which count
// nothing toward its heap, as psychoscript's fresh runtime's do (heap.rs
// 11): the meter's debt goes back to zero and the measure skips the slots.
// Call it once the built-ins are installed and before any script runs. The
// built-ins' accessor entries count as kept, so a fresh VM does not ask
// for a collection to compact a table that holds no garbage.
func (v *Vm) SealBuiltins() {
	v.gc.baseObjs, v.gc.baseStrs = Id(v.Heap.Len()), StrID(v.Atoms.bufs.Len())
	v.Atoms.sealBuiltins()
	v.Heap.accsKept = len(v.Heap.accs)
	if v.HeapMeter != nil {
		v.HeapMeter.Debt, v.HeapMeter.Measured = 0, 0
	}
}

// checkTemplate panics unless v is in the state Clone can copy, apart from
// its payloads, which Heap.clone checks as it walks the objects.
func (v *Vm) checkTemplate() {
	// Anything a run creates must be absent.
	switch {
	case len(v.Frames) != 0 || len(v.Stack) != 0 || len(v.handlers) != 0:
		panic("vm: Clone of a running VM")
	case len(v.Cells) != 0 || len(v.Consts) != 0 || len(v.Protos) != 0 || len(v.templates) != 0 || len(v.lineStarts) != 0:
		panic("vm: Clone of a VM with a loaded program")
	case v.Jobs.Len() != 0 || len(v.Inbox) != 0 || len(v.Coroutines) != 0:
		panic("vm: Clone of a VM with pending work")
	case len(v.bigints) != 0:
		panic("vm: Clone of a VM holding BigInts")
	}
}

// clone copies the heap for Vm.Clone, whose contract it follows: the copy
// writes into nothing h holds. Element lists are carved from one block with
// capacity cut to length so an append moves out of the block instead of
// overwriting its neighbor. Non-empty property tables and key indexes stay
// shared copy-on-write via PropTable.shared until Heap.ownProps copies them
// on first write. Native payloads stay shared, each marked in sharedNatives
// for OwnNative. Any other payload is one clone cannot copy, so it panics,
// for Vm.Clone.
func (h *Heap) clone() Heap {
	// Keep a bit per object for a shared native payload and one for lists
	// to carve; keep lists on the stack for typical templates.
	words := (h.objs.Len() + 63) / 64
	shared := make([]uint64, words)
	var listsBuf [64]uint64
	var lists []uint64
	if words <= len(listsBuf) {
		lists = listsBuf[:words]
	} else {
		lists = make([]uint64, words)
	}

	// Validate payloads, mark shared natives, count element lists, and record
	// objects whose property or element lists need post-clone adjustment.
	// Property lists and indexes stay shared copy-on-write until mutated.
	items := 0
	for i := range h.objs.Len() {
		o := h.objs.At(i)
		switch p := o.Payload.(type) {
		case nil:
		case *NativeData:
			shared[i/64] |= 1 << (i % 64)
		default:
			panic(fmt.Sprintf("vm: Clone of a VM holding a %T payload", p))
		}
		items += len(o.Items)
		if cap(o.Props.List) != 0 || o.Props.index != nil || o.Items != nil {
			lists[i/64] |= 1 << (i % 64)
		}
	}

	// Copy the objects and allocate only the element block (if any).
	objs := h.objs.clone()
	var itemBlock []Value
	if items > 0 {
		itemBlock = make([]Value, 0, items)
	}

	// Mark non-empty property tables copy-on-write and carve element lists.
	for w, word := range lists {
		for ; word != 0; word &= word - 1 {
			o := objs.At(w*64 + bits.TrailingZeros64(word))
			if len(o.Props.List) > 0 || o.Props.index != nil {
				o.Props.shared = true
			} else if cap(o.Props.List) != 0 {
				o.Props.List = nil
			}
			if o.Items != nil {
				o.Items = carve(&itemBlock, o.Items)
			}
		}
	}

	// Copy the shape tree, sharing append-only edge slices with capacity cut
	// to length so a clone's first append allocates its own backing array.
	shapes := make([]shapeNode, len(h.shapes))
	for i, n := range h.shapes {
		if len(n.edges) > 0 {
			n.edges = n.edges[:len(n.edges):len(n.edges)]
		}
		n.more = maps.Clone(n.more)
		shapes[i] = n
	}

	// The accessor table is shared with its capacity cut, so the clone's
	// first SetAccessor copies it rather than writing past the template's.
	// The free list is copied, since New pops from it in place. Every
	// native payload the objects point at is now shared.
	return Heap{
		objs: objs, Shape: h.Shape, shapes: shapes,
		accs: h.accs[:len(h.accs):len(h.accs)], accsKept: h.accsKept,
		free: append([]Id(nil), h.free...), clockBase: h.clockBase,
		sharedNatives: shared,
	}
}

// carve appends src to *block, which has room for it, and returns the copy
// with its capacity cut to its length. An empty src gives an empty list with
// no capacity.
func carve[T any](block *[]T, src []T) []T {
	// Append into the block's spare room, then slice the copy back off.
	start := len(*block)
	*block = append(*block, src...)
	return (*block)[start:len(*block):len(*block)]
}

// cloneBufs copies the entries for clone. Sealed built-in chunks and holes
// stay shared, since nothing writes to them during execution.
func (s *Strings) cloneBufs() fixedChunkList[StrEntry] {
	// Share sealed built-in chunks and copy only the remaining mutable tail.
	if s.holes == 0 {
		if s.sealedChunks == 0 {
			return s.bufs.clone()
		}
		total := len(s.bufs.chunks)
		sealed := min(s.sealedChunks, total)
		out := fixedChunkList[StrEntry]{chunks: make([]*[chunkLen]StrEntry, total), n: s.bufs.n}
		copy(out.chunks[:sealed], s.bufs.chunks[:sealed])
		if rem := total - sealed; rem > 0 {
			block := make([][chunkLen]StrEntry, rem)
			for i := range rem {
				block[i] = *s.bufs.chunks[sealed+i]
				out.chunks[sealed+i] = &block[i]
			}
		}
		return out
	}

	// Otherwise copy only the chunks that hold strings.
	out := fixedChunkList[StrEntry]{chunks: make([]*[chunkLen]StrEntry, len(s.bufs.chunks)), n: s.bufs.n}
	for i, ch := range s.bufs.chunks {
		if ch == s.hole {
			out.chunks[i] = ch
			continue
		}
		cp := new([chunkLen]StrEntry)
		*cp = *ch
		out.chunks[i] = cp
	}
	return out
}

// clone copies the string table for Vm.Clone: mutable entry chunks and the
// atom list are copied, sealed built-in chunks and interned built-in names
// stay shared read-only, and text is shared since it is never written. The
// clone starts with no extensible string, so only the source appends to the
// buffer, past every text the two share.
func (s *Strings) clone() Strings {
	// Share s's immutable intern map as the clone's baseInterned.
	var base, interned map[string]Atom
	switch {
	case s.baseInterned == nil:
		if atomic.LoadUint32(&s.cloned) == 0 {
			atomic.StoreUint32(&s.cloned, 1)
		}
		base = s.Interned
	case len(s.Interned) == 0:
		base = s.baseInterned
	default:
		base = s.baseInterned
		interned = maps.Clone(s.Interned)
	}

	// Copy mutable entry chunks, atom list, index atom bits, free list, and clock.
	sealed := 0
	if s.holes == 0 {
		sealed = s.sealedChunks
	}
	return Strings{
		bufs:         s.cloneBufs(),
		hole:         s.hole,
		holes:        s.holes,
		sealedChunks: sealed,
		AtomStrs:     append([]StrID(nil), s.AtomStrs...),
		Interned:     interned,
		baseInterned: base,
		indexAtoms:   append([]uint64(nil), s.indexAtoms...),
		free:         append([]StrID(nil), s.free...),
		clockBase:    s.clockBase,
	}
}
