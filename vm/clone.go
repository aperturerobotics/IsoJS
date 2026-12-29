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
// property list, key index, element list and shape node is copied. What
// stays shared is immutable: string text, accessor halves (SetAccessor
// replaces them, never writes them), Go functions, and native function
// payloads, which Heap.OwnNative copies before any write, in the clone and,
// once cloned, in t. A host function that captured Go state of its own when
// it was installed still holds that same state in every clone; the host must
// give each clone its own (see console.Rebind).
//
// The clone gets its own run state, random seed, clocks and meters from host
// and limits, as New gives them. Everything t holds is the clone's
// built-ins, which count nothing toward its heap, as SealBuiltins makes
// them for an installed VM.
func (t *Vm) Clone(host RunHost, limits Limits) *Vm {
	// Refuse a VM that has run, then copy its strings and heap into a new VM.
	t.checkTemplate()
	v := assemble(host, limits, t.Atoms.clone())
	v.Heap = t.Heap.clone()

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
// writes into nothing h holds. Property lists, key indexes and element lists
// are carved from one block each, every list's capacity cut to its length so
// an append moves it out of the block instead of overwriting its neighbor.
// Native payloads stay shared, each marked in sharedNatives for OwnNative.
// Any other payload is one clone cannot copy, so it panics, for Vm.Clone.
func (h *Heap) clone() Heap {
	// Keep a bit per object for a shared native payload and one for lists
	// to carve.
	shared := make([]uint64, (h.objs.Len()+63)/64)
	lists := make([]uint64, len(shared))

	// Size one block for each kind of list, marking each native payload as
	// shared and refusing any other. Only an object with a list that has
	// room is marked to carve: one with neither leaves no capacity to
	// write into the template's, and most built-ins are such functions.
	// The pass reads the template, whose lines stay cached from one clone
	// to the next, rather than the copy, which is new memory.
	props, index, indexed, items := 0, 0, 0, 0
	for i := range h.objs.Len() {
		o := h.objs.At(i)
		switch p := o.Payload.(type) {
		case nil:
		case *NativeData:
			shared[i/64] |= 1 << (i % 64)
		default:
			panic(fmt.Sprintf("vm: Clone of a VM holding a %T payload", p))
		}
		props += len(o.Props.List)
		if o.Props.index != nil {
			index += len(o.Props.index.slots)
			indexed++
		}
		items += len(o.Items)
		if cap(o.Props.List) != 0 || o.Props.index != nil || o.Items != nil {
			lists[i/64] |= 1 << (i % 64)
		}
	}

	// Copy the objects, and allocate the blocks their lists move into.
	objs := h.objs.clone()
	propBlock := make([]Prop, 0, props)
	indexBlock := make([]int32, 0, index)
	indexHeads := make([]propIndex, indexed)
	itemBlock := make([]Value, 0, items)

	// Point each marked object's lists at its copy.
	for w, word := range lists {
		for ; word != 0; word &= word - 1 {
			o := objs.At(w*64 + bits.TrailingZeros64(word))
			o.Props.List = carve(&propBlock, o.Props.List)
			if o.Props.index != nil {
				x := o.Props.index
				indexHeads[0] = propIndex{slots: carve(&indexBlock, x.slots), base: x.base}
				o.Props.index = &indexHeads[0]
				indexHeads = indexHeads[1:]
			}
			if o.Items != nil {
				o.Items = carve(&itemBlock, o.Items)
			}
		}
	}

	// Copy the shape tree; its transition lists and maps are written as
	// shapes are added.
	shapes := make([]shapeNode, len(h.shapes))
	for i, n := range h.shapes {
		n.edges = append([]shapeEdge(nil), n.edges...)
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

// cloneBufs copies the entries for clone. Holes stay shared, since nothing
// writes to them.
func (s *Strings) cloneBufs() fixedChunkList[StrEntry] {
	// A table with no hole copies as one block.
	if s.holes == 0 {
		return s.bufs.clone()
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

// clone copies the string table for Vm.Clone: entries and the atom list are
// copied, text is shared since it is never written. The clone starts with
// no extensible string, so only the source appends to the buffer, past every
// text the two share.
func (s *Strings) clone() Strings {
	// Copy the entry chunks, the atom list, the intern map, the index atom
	// bits, the free list and the clock base.
	return Strings{
		bufs:       s.cloneBufs(),
		hole:       s.hole,
		holes:      s.holes,
		AtomStrs:   append([]StrID(nil), s.AtomStrs...),
		Interned:   maps.Clone(s.Interned),
		indexAtoms: append([]uint64(nil), s.indexAtoms...),
		free:       append([]StrID(nil), s.free...),
		clockBase:  s.clockBase,
	}
}
