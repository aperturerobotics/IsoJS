package snapshot

import (
	"math"
	"math/bits"
	"unsafe"
)

// AllocatedBytes provides a detailed approximate breakdown of heap and VM-table
// memory allocated by a IsoJS VM or session, in bytes.
type AllocatedBytes struct {
	// HeapChunks accounts for heap object slab capacities.
	HeapChunks uint64
	// HeapPayload accounts for per-object property maps and kind-specific backing buffers.
	HeapPayload uint64
	// ProtosOwned accounts for VM-owned bytecode prototypes and metadata.
	ProtosOwned uint64
	// ProtosShared accounts for shared prototypes and metadata deduplicated via seenShared.
	ProtosShared uint64
	// Atoms accounts for string and atom interner arenas and index maps.
	Atoms uint64
	// VMTables accounts for execution stacks, frames, globals, constants, GC tables, and inbox.
	VMTables uint64
	// Host accounts for host function tables, globals, in-flight calls, and host data.
	Host uint64
}

// saturatingAdd adds two uint64 values, clamping at math.MaxUint64 on overflow.
func saturatingAdd(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// saturatingMul multiplies two uint64 values, clamping at math.MaxUint64 on overflow.
func saturatingMul(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxUint64/b {
		return math.MaxUint64
	}
	return a * b
}

// Total returns the total allocated bytes across all categories (saturating on overflow).
func (a AllocatedBytes) Total() uint64 {
	// Sum all seven allocation categories with saturation.
	total := saturatingAdd(a.HeapChunks, a.HeapPayload)
	total = saturatingAdd(total, a.ProtosOwned)
	total = saturatingAdd(total, a.ProtosShared)
	total = saturatingAdd(total, a.Atoms)
	total = saturatingAdd(total, a.VMTables)
	return saturatingAdd(total, a.Host)
}

// AddAssign adds rhs into a in place, saturating each category on overflow.
func (a *AllocatedBytes) AddAssign(rhs AllocatedBytes) {
	// Accumulate each allocation category with saturating addition.
	a.HeapChunks = saturatingAdd(a.HeapChunks, rhs.HeapChunks)
	a.HeapPayload = saturatingAdd(a.HeapPayload, rhs.HeapPayload)
	a.ProtosOwned = saturatingAdd(a.ProtosOwned, rhs.ProtosOwned)
	a.ProtosShared = saturatingAdd(a.ProtosShared, rhs.ProtosShared)
	a.Atoms = saturatingAdd(a.Atoms, rhs.Atoms)
	a.VMTables = saturatingAdd(a.VMTables, rhs.VMTables)
	a.Host = saturatingAdd(a.Host, rhs.Host)
}

// ArcOverhead returns the control-block overhead modeled for shared reference-counted objects.
func ArcOverhead() uint64 {
	return uint64(unsafe.Sizeof(uintptr(0))) * 2
}

// SliceBytes returns the backing-array allocation of a typed slice in bytes.
func SliceBytes[T any](s []T) uint64 {
	var zero T
	return saturatingMul(uint64(cap(s)), uint64(unsafe.Sizeof(zero)))
}

// HashTableBytes estimates bucket-table allocation for a hash map or set with capacity cap.
func HashTableBytes(entrySize uint64, capHint int) uint64 {
	// Return zero for empty tables; otherwise round up to a power-of-two bucket count at 7/8 load.
	if capHint <= 0 {
		return 0
	}
	c := uint64(capHint)
	needed := (saturatingMul(c, 8) + 6) / 7
	if needed < 4 {
		needed = 4
	}
	buckets := nextPowerOfTwo(needed)
	return saturatingMul(buckets, saturatingAdd(entrySize, 1))
}

func nextPowerOfTwo(n uint64) uint64 {
	// Round up to the smallest power of two >= n, saturating on overflow.
	if n <= 1 {
		return 1
	}
	shift := bits.Len64(n - 1)
	if shift >= 64 {
		return math.MaxUint64
	}
	return 1 << shift
}

func markSeen(seen map[uintptr]struct{}, addr uintptr) bool {
	if addr == 0 {
		return false
	}
	if _, exists := seen[addr]; exists {
		return false
	}
	seen[addr] = struct{}{}
	return true
}

func sharedBytesSize(sb *SharedBytes, seen map[uintptr]struct{}) uint64 {
	if sb == nil {
		return 0
	}
	if !markSeen(seen, sb.Addr()) {
		return 0
	}
	return saturatingAdd(
		saturatingAdd(ArcOverhead(), uint64(unsafe.Sizeof(*sb))),
		sb.TryCapacity(),
	)
}

// hostValueBytes iteratively accounts for heap allocations inside root without recursing.
func hostValueBytes(root *HostValue, seen map[uintptr]struct{}) uint64 {
	// A nil root owns no bytes.
	if root == nil {
		return 0
	}

	// Traverse nested containers using an explicit work stack to avoid call-stack overflow.
	var total uint64
	stack := []*HostValue{root}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if v == nil {
			continue
		}
		switch v.Kind {
		case HostValString:
			total = saturatingAdd(total, v.Str.HeapBytes())
		case HostValArray:
			total = saturatingAdd(total, SliceBytes(v.Array))
			for _, item := range v.Array {
				if item != nil {
					stack = append(stack, item)
				}
			}
		case HostValObject:
			total = saturatingAdd(total, SliceBytes(v.Object))
			for i := range v.Object {
				total = saturatingAdd(total, v.Object[i].Key.HeapBytes())
				stack = append(stack, &v.Object[i].Val)
			}
		case HostValMap:
			total = saturatingAdd(total, SliceBytes(v.Map))
			for i := range v.Map {
				stack = append(stack, &v.Map[i].Key, &v.Map[i].Val)
			}
		case HostValSet:
			total = saturatingAdd(total, SliceBytes(v.Set))
			for i := range v.Set {
				stack = append(stack, &v.Set[i])
			}
		case HostValError, HostValLocated:
			if v.Err != nil {
				total = saturatingAdd(total, uint64(unsafe.Sizeof(*v.Err)))
				total = saturatingAdd(total, v.Err.Name.HeapBytes())
				total = saturatingAdd(total, v.Err.Message.HeapBytes())
				total = saturatingAdd(total, SliceBytes(v.Err.Fields))
				if v.Err.Cause != nil {
					total = saturatingAdd(total, uint64(unsafe.Sizeof(HostValue{})))
					stack = append(stack, v.Err.Cause)
				}
				for i := range v.Err.Fields {
					total = saturatingAdd(total, v.Err.Fields[i].Key.HeapBytes())
					stack = append(stack, &v.Err.Fields[i].Val)
				}
			}
		case HostValFailure:
			if v.Failure != nil {
				total = saturatingAdd(total, v.Failure.HeapBytes())
			}
		case HostValRegExp:
			total = saturatingAdd(total, v.RegExpSource.HeapBytes())
			total = saturatingAdd(total, uint64(len(v.RegExpFlags)))
		case HostValURL:
			total = saturatingAdd(total, uint64(len(v.URLHref)))
		case HostValSearchParams, HostValHeaders:
			total = saturatingAdd(total, SliceBytes(v.Pairs))
			for _, pair := range v.Pairs {
				total = saturatingAdd(total, uint64(len(pair[0])+len(pair[1])))
			}
		case HostValBytes, HostValBuffer:
			total = saturatingAdd(total, SliceBytes(v.Bytes))
		case HostValTypedArray:
			if v.TypedArr != nil {
				total = saturatingAdd(total, sharedBytesSize(v.TypedArr.Buf, seen))
			}
		}
	}
	return total
}

// dataBytes iteratively accounts for heap allocations inside root without recursing.
func dataBytes(root *Data) uint64 {
	// A nil root owns no bytes.
	if root == nil {
		return 0
	}

	// Traverse nested Data arrays and objects using an explicit stack.
	var total uint64
	stack := []*Data{root}
	for len(stack) > 0 {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch d.Kind {
		case DataString:
			total = saturatingAdd(total, d.Str.HeapBytes())
		case DataArray:
			total = saturatingAdd(total, SliceBytes(d.Array))
			for i := range d.Array {
				stack = append(stack, &d.Array[i])
			}
		case DataObject:
			total = saturatingAdd(total, SliceBytes(d.Object))
			for i := range d.Object {
				total = saturatingAdd(total, d.Object[i].Key.HeapBytes())
				stack = append(stack, &d.Object[i].Val)
			}
		}
	}
	return total
}

func settlementBytes(s *Settlement, seen map[uintptr]struct{}) uint64 {
	if s == nil {
		return 0
	}
	switch s.Kind {
	case SettlementFailure:
		if s.Failure != nil {
			return s.Failure.HeapBytes()
		}
	case SettlementHost:
		if s.Host != nil {
			bytes := uint64(unsafe.Sizeof(*s.Host))
			bytes = saturatingAdd(bytes, uint64(len(s.Host.Label)))
			bytes = saturatingAdd(bytes, uint64(len(s.Host.Owner)))
			return saturatingAdd(bytes, hostValueBytes(&s.Host.Result, seen))
		}
	case SettlementLost:
		return uint64(len(s.LostMsg))
	}
	return 0
}

func frameBytes(f *Frame) uint64 {
	if f == nil {
		return 0
	}
	return saturatingAdd(uint64(unsafe.Sizeof(*f)), SliceBytes(f.Upvals))
}

func savedFrameBytes(sf *SavedFrame) uint64 {
	if sf == nil {
		return 0
	}
	bytes := uint64(unsafe.Sizeof(*sf))
	bytes = saturatingAdd(bytes, frameBytes(sf.Frame))
	return saturatingAdd(bytes, SliceBytes(sf.Stack))
}

func objPayloadBytes(o *Obj, seen map[uintptr]struct{}) uint64 {
	// Account for own property table and insertion-order slice.
	propEntry := uint64(unsafe.Sizeof(Atom(0))) + uint64(unsafe.Sizeof(PropSlot{}))
	bytes := HashTableBytes(propEntry, len(o.Props))
	bytes = saturatingAdd(bytes, SliceBytes(o.PropOrder))

	// Add kind-specific backing allocations.
	switch o.Kind {
	case KindArray:
		bytes = saturatingAdd(bytes, SliceBytes(o.Array))
	case KindClosure:
		if o.Closure != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.Closure)))
			bytes = saturatingAdd(bytes, SliceBytes(o.Closure.Upvals))
		}
	case KindMap, KindSet, KindWeakMap, KindWeakSet:
		if o.Map != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.Map)))
			bytes = saturatingAdd(bytes, SliceBytes(o.Map.Entries))
		}
	case KindRegExp:
		if o.RegExp != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.RegExp)))
			bytes = saturatingAdd(bytes, uint64(len(o.RegExp.Source)+len(o.RegExp.Flags)))
		}
	case KindURL:
		bytes = saturatingAdd(bytes, uint64(len(o.URLHref)))
	case KindHeaders:
		bytes = saturatingAdd(bytes, SliceBytes(o.Headers))
		for _, pair := range o.Headers {
			bytes = saturatingAdd(bytes, uint64(len(pair[0])+len(pair[1])))
		}
	case KindTypedArray:
		if o.TypedArr != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.TypedArr)))
			bytes = saturatingAdd(bytes, sharedBytesSize(o.TypedArr.Buf, seen))
		}
	case KindArrayBuffer:
		bytes = saturatingAdd(bytes, SliceBytes(o.ArrayBuf))
	case KindError:
		bytes = saturatingAdd(bytes, uint64(len(o.ErrorName)+len(o.ErrorMsg)))
	case KindBound:
		if o.Bound != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.Bound)))
			bytes = saturatingAdd(bytes, SliceBytes(o.Bound.Args))
		}
	case KindPromise:
		if o.Promise != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.Promise)))
			bytes = saturatingAdd(bytes, SliceBytes(o.Promise.Reactions))
			if o.Promise.Thrown != nil {
				bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.Promise.Thrown)))
				bytes = saturatingAdd(bytes, uint64(len(o.Promise.Thrown.Trace)))
			}
		}
	case KindGenerator:
		if o.Generator != nil {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*o.Generator)))
			bytes = saturatingAdd(bytes, savedFrameBytes(o.Generator.Frame))
		}
	case KindBigIntObj:
		bytes = saturatingAdd(bytes, uint64(len(o.BigIntHex)))
	}
	return bytes
}

func protoBodyBytes(p *FuncProto) uint64 {
	if p == nil {
		return 0
	}
	bytes := saturatingAdd(ArcOverhead(), uint64(unsafe.Sizeof(*p)))
	bytes = saturatingAdd(bytes, SliceBytes(p.Code))
	return saturatingAdd(bytes, SliceBytes(p.IC))
}

func protoMetaBytes(m *ProtoMeta) uint64 {
	// Charge the struct, its name, positions and source text; a nil meta owns nothing.
	if m == nil {
		return 0
	}
	bytes := saturatingAdd(ArcOverhead(), uint64(unsafe.Sizeof(*m)))
	bytes = saturatingAdd(bytes, uint64(len(m.Name)))
	bytes = saturatingAdd(bytes, SliceBytes(m.Pos))
	return saturatingAdd(bytes, uint64(len(m.Source)))
}

func atomsBytes(s *Strings) uint64 {
	// A nil string table owns no bytes.
	if s == nil {
		return 0
	}

	// Account for string buffer table, atom list, and reverse index map.
	bytes := SliceBytes(s.Bufs)
	for _, b := range s.Bufs {
		bytes = saturatingAdd(bytes, uint64(len(b.Text)))
	}
	bytes = saturatingAdd(bytes, SliceBytes(s.Atoms))
	for _, a := range s.Atoms {
		bytes = saturatingAdd(bytes, uint64(len(a)))
	}
	entrySize := uint64(unsafe.Sizeof("")) + uint64(unsafe.Sizeof(Atom(0)))
	bytes = saturatingAdd(bytes, HashTableBytes(entrySize, len(s.AtomIndex)))
	return bytes
}

func loadedCodeBytes(lc *LoadedCodeState, seen map[uintptr]struct{}) uint64 {
	// A nil loaded code state owns no bytes.
	if lc == nil {
		return 0
	}
	bytes := uint64(unsafe.Sizeof(*lc))
	bytes = saturatingAdd(bytes, SliceBytes(lc.Sources))
	bytes = saturatingAdd(bytes, SliceBytes(lc.Loads))
	for _, src := range lc.Sources {
		if src == nil {
			continue
		}
		if markSeen(seen, uintptr(unsafe.Pointer(src))) {
			bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*src)))
			bytes = saturatingAdd(bytes, uint64(len(src.Name)+len(src.Code)))
		}
	}
	return bytes
}

func hostBytes(vm *VM, seen map[uintptr]struct{}) uint64 {
	// A VM without a host owns no host bytes.
	if vm.Host == nil {
		return 0
	}
	h := vm.Host

	// Account for host globals, function entries, in-flight calls, and queued restarts.
	bytes := SliceBytes(h.Globals)
	for i := range h.Globals {
		bytes = saturatingAdd(bytes, uint64(len(h.Globals[i].Name)))
		bytes = saturatingAdd(bytes, hostValueBytes(&h.Globals[i].Value, seen))
	}
	bytes = saturatingAdd(bytes, SliceBytes(h.Functions))
	for _, fn := range h.Functions {
		bytes = saturatingAdd(bytes, uint64(len(fn.Label)+len(fn.Owner)))
	}
	bytes = saturatingAdd(bytes, SliceBytes(h.Calls))
	for _, c := range h.Calls {
		if c == nil {
			continue
		}
		bytes = saturatingAdd(bytes, uint64(unsafe.Sizeof(*c))+uint64(len(c.Label)+len(c.Key)))
		bytes = saturatingAdd(bytes, SliceBytes(c.Args))
		for i := range c.Args {
			bytes = saturatingAdd(bytes, hostValueBytes(&c.Args[i], seen))
		}
		if c.DurableData != nil {
			bytes = saturatingAdd(bytes, dataBytes(c.DurableData))
		}
	}

	// Account for queued restarts, local host functions, and run metadata.
	bytes = saturatingAdd(bytes, SliceBytes(h.Restarts))
	for i := range h.Restarts {
		r := &h.Restarts[i]
		bytes = saturatingAdd(bytes, uint64(len(r.Label)+len(r.Key)))
		bytes = saturatingAdd(bytes, SliceBytes(r.Args))
		for j := range r.Args {
			bytes = saturatingAdd(bytes, hostValueBytes(&r.Args[j], seen))
		}
		if r.DurableData != nil {
			bytes = saturatingAdd(bytes, dataBytes(r.DurableData))
		}
	}
	bytes = saturatingAdd(bytes, SliceBytes(h.LocalFns))
	bytes = saturatingAdd(bytes, uint64(len(h.HostData))*uint64(unsafe.Sizeof(any(nil))))
	if h.Run != nil {
		meta := h.Run.Metadata()
		bytes = saturatingAdd(bytes, dataBytes(&meta))
	}
	return bytes
}

// MeasureAllocated computes a detailed approximate allocation breakdown for vm,
// deduplicating shared prototypes, module sources, and shared byte buffers via seenShared.
// Passing a nil vm returns a zero AllocatedBytes.
func MeasureAllocated(vm *VM, seenShared map[uintptr]struct{}) AllocatedBytes {
	// A nil VM measures as zero, and a nil dedup set is replaced by a private one.
	if vm == nil {
		return AllocatedBytes{}
	}
	if seenShared == nil {
		seenShared = make(map[uintptr]struct{})
	}

	// 1. Heap chunk slabs and per-object payloads.
	heapChunks := SliceBytes(vm.Heap.Objs)
	var heapPayload uint64
	for i := range vm.Heap.Objs {
		heapPayload = saturatingAdd(heapPayload, objPayloadBytes(&vm.Heap.Objs[i], seenShared))
	}

	// 2. VM execution, global, constant, GC, job, and inbox tables.
	vmTables := measureVMTables(vm, seenShared)

	// 3. Bytecode prototypes, separating VM-owned vs shared boot/compiled prototypes.
	protosOwned, protosShared := measureProtos(vm, seenShared)

	// 4. String/atom interner and host tables.
	atoms := atomsBytes(vm.Atoms)
	host := hostBytes(vm, seenShared)

	return AllocatedBytes{
		HeapChunks:   heapChunks,
		HeapPayload:  heapPayload,
		ProtosOwned:  protosOwned,
		ProtosShared: protosShared,
		Atoms:        atoms,
		VMTables:     vmTables,
		Host:         host,
	}
}

func measureVMTables(vm *VM, seen map[uintptr]struct{}) uint64 {
	// Sum core VM slice and hash-table capacities.
	gmEntry := uint64(unsafe.Sizeof(Atom(0))) + uint64(unsafe.Sizeof(Value{}))
	vmTables := SliceBytes(vm.Cells)
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Stack))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Frames))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.SpareFrames))

	// Sum the handler and global tables.
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Handlers))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Globals))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.GlobalNames))
	vmTables = saturatingAdd(vmTables, HashTableBytes(gmEntry, len(vm.GlobalMap)))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Consts))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Templates))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.TemplateObjs))

	// Sum the queues, logs and per-collection tables.
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Jobs))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Inbox))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Coroutines))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.FreeCoroutines))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Logs))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.CharStrs))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.LazyBuiltins))

	// Sum the collector bookkeeping and fixed size fields.
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.Heap.Marks))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.GC.MarkStack))
	vmTables = saturatingAdd(vmTables, SliceBytes(vm.GC.FreeList))
	vmTables = saturatingAdd(vmTables, uint64(unsafe.Sizeof(vm.Limits)))
	vmTables = saturatingAdd(vmTables, uint64(len(vm.Code)))

	// Sum per-entry dynamic buffers inside frames, templates, jobs, inbox, coroutines, and modules.
	// Frames and spare frames own their upvalue lists.
	for _, f := range vm.Frames {
		vmTables = saturatingAdd(vmTables, frameBytes(f))
	}
	for _, f := range vm.SpareFrames {
		vmTables = saturatingAdd(vmTables, frameBytes(f))
	}
	for _, t := range vm.Templates {
		vmTables = saturatingAdd(vmTables, SliceBytes(t.Cooked))
		vmTables = saturatingAdd(vmTables, SliceBytes(t.Raw))
	}

	// Jobs, inbox entries and coroutines own variable sized payloads.
	for _, j := range vm.Jobs {
		vmTables = saturatingAdd(vmTables, SliceBytes(j.Args))
	}
	for i := range vm.Inbox {
		vmTables = saturatingAdd(vmTables, settlementBytes(&vm.Inbox[i].Settlement, seen))
	}
	for _, c := range vm.Coroutines {
		vmTables = saturatingAdd(vmTables, savedFrameBytes(c.Saved))
	}
	for _, log := range vm.Logs {
		vmTables = saturatingAdd(vmTables, uint64(len(log)))
	}

	// BigInt text and loaded code are charged last.
	for _, big := range vm.BigInts.Values {
		vmTables = saturatingAdd(vmTables, uint64(len(big)))
	}
	vmTables = saturatingAdd(vmTables, loadedCodeBytes(vm.LoadedCode, seen))
	return vmTables
}

// metaOwner says which accounting bucket a prototype metadata block is charged to.
type metaOwner uint8

const (
	// metaLocal means only this VM holds the metadata.
	metaLocal metaOwner = iota
	// metaShared means the boot image or an earlier VM already holds the metadata.
	metaShared
)

// metaOwnership classifies the metadata block at addr against the boot image and the metadata already charged as shared.
func metaOwnership(addr uintptr, bootMetas, seenShared map[uintptr]struct{}) metaOwner {
	_, inBoot := bootMetas[addr]
	_, alreadySeen := seenShared[addr]
	if inBoot || alreadySeen {
		return metaShared
	}
	return metaLocal
}

func measureProtos(vm *VM, seenShared map[uintptr]struct{}) (owned, shared uint64) {
	// Identify prototypes belonging to a shared BootImage so they are deduplicated across VMs.
	bootProtos := make(map[uintptr]struct{})
	bootMetas := make(map[uintptr]struct{})
	if vm.Host != nil && vm.Host.BootImage != nil {
		for _, p := range vm.Host.BootImage.Protos {
			if p != nil {
				bootProtos[uintptr(unsafe.Pointer(p))] = struct{}{}
				if p.Meta != nil {
					bootMetas[uintptr(unsafe.Pointer(p.Meta))] = struct{}{}
				}
			}
		}
	}

	// Collect all prototypes referenced by this VM, deduplicating local references.
	owned = SliceBytes(vm.Protos)
	seenLocalProtos := make(map[uintptr]struct{})
	seenLocalMetas := make(map[uintptr]struct{})
	allProtos := make([]*FuncProto, 0, len(vm.Protos)+1)
	allProtos = append(allProtos, vm.Protos...)
	if vm.NativeProto != nil {
		allProtos = append(allProtos, vm.NativeProto)
	}

	// Charge each prototype once, as shared when the boot image or another VM already counted it, otherwise as owned.
	for _, p := range allProtos {
		if p == nil {
			continue
		}
		pAddr := uintptr(unsafe.Pointer(p))
		_, inBoot := bootProtos[pAddr]
		if inBoot {
			if markSeen(seenShared, pAddr) {
				shared = saturatingAdd(shared, protoBodyBytes(p))
				if p.Meta != nil && markSeen(seenShared, uintptr(unsafe.Pointer(p.Meta))) {
					shared = saturatingAdd(shared, protoMetaBytes(p.Meta))
				}
			}
			continue
		}
		if !markSeen(seenLocalProtos, pAddr) {
			continue
		}
		owned = saturatingAdd(owned, protoBodyBytes(p))
		if p.Meta == nil {
			continue
		}
		mAddr := uintptr(unsafe.Pointer(p.Meta))
		if metaOwnership(mAddr, bootMetas, seenShared) == metaShared {
			if markSeen(seenShared, mAddr) {
				shared = saturatingAdd(shared, protoMetaBytes(p.Meta))
			}
		} else if markSeen(seenLocalMetas, mAddr) {
			owned = saturatingAdd(owned, protoMetaBytes(p.Meta))
		}
	}
	return owned, shared
}
