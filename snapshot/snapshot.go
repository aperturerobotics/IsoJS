package snapshot

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// Format is bumped whenever the shape of saved snapshot state changes.
const Format uint64 = 4

// Snapshot holds a run's saved state as plain JSON data with a validated header.
type Snapshot struct {
	Data map[string]any
}

// ToBytes serializes a Snapshot to JSON bytes for storage or transmission.
func ToBytes(state *Snapshot) []byte {
	// Marshal the snapshot's JSON map, returning nil on empty input or error.
	if state == nil || state.Data == nil {
		return nil
	}
	raw, err := json.Marshal(state.Data)
	if err != nil {
		return nil
	}
	return raw
}

// FromBytes deserializes a Snapshot produced by ToBytes.
func FromBytes(raw []byte) (*Snapshot, error) {
	// Unmarshal JSON into a map and validate it is an object.
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, &SnapshotError{Message: fmt.Sprintf("Invalid snapshot: %v.", err)}
	}
	if data == nil {
		return nil, invalidSnapshot("expected a JSON object.")
	}
	return &Snapshot{Data: data}, nil
}

// SnapshotError explains why a snapshot cannot be parsed or resumed.
type SnapshotError struct {
	Message string
}

func (e *SnapshotError) Error() string { return e.Message }

func invalidSnapshot(msg string) *SnapshotError {
	return &SnapshotError{Message: fmt.Sprintf("Invalid snapshot: %s", msg)}
}

// Base records the built-in object, string, atom, cell, and host function counts
// created by a fresh VM before user code executes.
type Base struct {
	Heap      int
	Bufs      int
	Atoms     int
	Cells     int
	Functions int
}

// BaseOf captures the current base counts of vm.
func BaseOf(vm *VM) Base {
	// Record current object, string, atom, cell, and host function counts.
	if vm == nil {
		return Base{}
	}
	bufs, atoms := vm.Atoms.Counts()
	fns := 0
	if vm.Host != nil {
		fns = len(vm.Host.Functions)
	}
	return Base{
		Heap:      vm.Heap.Len(),
		Bufs:      bufs,
		Atoms:     atoms,
		Cells:     len(vm.Cells),
		Functions: fns,
	}
}

func (b Base) toJSON() []any {
	return []any{
		float64(b.Heap),
		float64(b.Bufs),
		float64(b.Atoms),
		float64(b.Cells),
		float64(b.Functions),
	}
}

var (
	buildIDOnce    sync.Once
	cachedShape    uint64
	cachedBareBase []map[string]any
)

// vmShape computes a deterministic FNV-1a fingerprint of a fresh VM's built-in layout
// and native function order, without incorporating any memory addresses.
func vmShape(vm *VM) uint64 {
	// Fold heap length, built-in object kinds, prototypes, and native function names.
	h := fnvUint64LE(fnvOffsetBasis, uint64(vm.Heap.Len()))
	for _, obj := range vm.Heap.Objs {
		h = fnvUint64LE(h, uint64(obj.Kind))
		if obj.Proto != nil {
			h = fnvUint64LE(h, uint64(*obj.Proto)+1)
		} else {
			h = fnvUint64LE(h, 0)
		}
		if obj.Kind == KindNative {
			h = fnvUint64LE(h, uint64(len(obj.NativeName)))
			h = fnvBytes(h, []byte(obj.NativeName))
		}
		h = fnvUint64LE(h, uint64(len(obj.PropOrder)))
		for _, k := range obj.PropOrder {
			h = fnvUint64LE(h, uint64(k))
		}
	}
	for _, n := range vm.NativeList {
		h = fnvUint64LE(h, uint64(len(n.Name)))
		h = fnvBytes(h, []byte(n.Name))
	}
	return h
}

// BuildID returns the build identifier embedded in snapshots: package version plus
// a 16-hex digest of the fresh VM built-in layout.
func initBareBaseline() {
	buildIDOnce.Do(func() {
		fresh := NewVM(BareRunHost(), Limits{}, FreshStrings())
		cachedShape = vmShape(fresh)
		cachedBareBase = make([]map[string]any, len(fresh.Heap.Objs))
		for id := range fresh.Heap.Objs {
			enc, _ := encodeObj(&fresh.Heap.Objs[id], nil)
			cachedBareBase[id] = enc
		}
	})
}

func BuildID() string {
	initBareBaseline()
	return fmt.Sprintf("%s+%016x", PackageVersion, cachedShape)
}

func hashHex(data []byte) string {
	return fmt.Sprintf("%016x", fnvBytes(fnvOffsetBasis, data))
}

// stateHash computes a deterministic FNV-1a digest over the canonical JSON encoding of state.
func stateHash(state any) (string, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return "", invalidSnapshot(fmt.Sprintf("failed to hash state: %v", err))
	}
	return hashHex(raw), nil
}

// BytecodeHash computes a deterministic 16-hex FNV-1a digest of a compiled program's
// logical instructions, positions, local counts, and constant count (omitting ephemeral IC slots).
func BytecodeHash(program *Program) string {
	// Format each prototype's logical code, positions, and nlocals into a canonical string.
	var b strings.Builder
	if program != nil {
		for _, p := range program.Protos {
			if p == nil {
				continue
			}
			b.WriteString(formatLogicalCode(p.Code))
			b.WriteByte('|')
			if p.Meta != nil {
				b.WriteString(fmt.Sprintf("%v", p.Meta.Pos))
			} else {
				b.WriteString("[]")
			}
			b.WriteByte('|')
			b.WriteString(strconv.FormatUint(uint64(p.NLocals), 10))
			b.WriteByte('\n')
		}
		b.WriteString(strconv.Itoa(len(program.Consts)))
	} else {
		b.WriteByte('0')
	}
	return hashHex([]byte(b.String()))
}

// HostsIDWith computes the canonical 16-hex digest of host globals, optional capability scopes,
// and an optional boot-modules digest.
func HostsIDWith(globals []GlobalBinding, scopes []string, bootDigest string) string {
	// Recursively emit canonical host global shapes (hooks, durable, namespaces).
	var b strings.Builder
	var writeShape func(v *HostValue, label string)
	writeShape = func(v *HostValue, label string) {
		switch v.Kind {
		case HostValFunction:
			b.WriteString(label)
			if v.Fn != nil && v.Fn.Snapshot != nil {
				b.WriteString("+;")
			} else {
				b.WriteString(";")
			}
			if v.Fn != nil {
				for i := range v.Fn.Properties {
					p := &v.Fn.Properties[i]
					writeShape(&p.Val, label+"."+p.Key.String())
				}
			}
		case HostValDurable:
			b.WriteString(label)
			b.WriteString("~;")
			if v.Durable != nil {
				for i := range v.Durable.Properties {
					p := &v.Durable.Properties[i]
					writeShape(&p.Val, label+"."+p.Key.String())
				}
			}
		case HostValNamespace:
			b.WriteString(label)
			b.WriteString("*;")
		case HostValObject:
			for i := range v.Object {
				f := &v.Object[i]
				writeShape(&f.Val, label+"."+f.Key.String())
			}
		}
	}

	// Fold globals, then optional capability scopes, then optional boot digest.
	for i := range globals {
		g := &globals[i]
		b.WriteString(g.Name)
		b.WriteByte(',')
		writeShape(&g.Value, g.Name)
		b.WriteByte('\n')
	}
	if len(scopes) > 0 {
		b.WriteString("\x00scope:")
		for _, scope := range scopes {
			b.WriteString(fmt.Sprintf("%d:%s;", len(scope), scope))
		}
	}
	if bootDigest != "" {
		b.WriteString("\x00boot:")
		b.WriteString(bootDigest)
	}
	return hashHex([]byte(b.String()))
}

// Capture carries run-level context required beyond the VM to capture a Snapshot.
type Capture struct {
	Code       string
	TypeScript bool
	Program    *Program
	Active     time.Duration
	Carried    Carried
}

// RunningCall identifies an in-flight host call that blocked snapshot capture.
type RunningCall struct {
	Call  uint64
	Label string
}

// RefusalKind discriminates why a snapshot capture was refused.
type RefusalKind uint8

const (
	// RefusalRunning indicates one or more non-suspendable host calls are in flight.
	RefusalRunning RefusalKind = iota
	// RefusalOther indicates a state serialization or compilation error.
	RefusalOther
)

// Refusal explains why CaptureSnapshot could not save the VM state.
type Refusal struct {
	Kind    RefusalKind
	Running []RunningCall
	Message string
}

func (r *Refusal) Error() string {
	if r.Kind == RefusalRunning {
		return fmt.Sprintf("snapshot refused: %d host call(s) still running", len(r.Running))
	}
	return r.Message
}

// CaptureSnapshot saves vm's state into a Snapshot at a safe point.
// It refuses if any blocking, function-holding, or unstarted durable calls are in flight.
func CaptureSnapshot(vm *VM, c *Capture) (*Snapshot, *Refusal) {
	if vm == nil || c == nil {
		return nil, &Refusal{Kind: RefusalOther, Message: "nil VM or capture context"}
	}

	// Reject capture if any non-suspendable host calls are currently in flight.
	var running []RunningCall
	if vm.Host != nil {
		for _, call := range vm.Host.Calls {
			if call == nil {
				continue
			}
			blocked := call.HoldsFunctions
			if !blocked {
				switch call.Kind {
				case CallBlocking:
					blocked = true
				case CallIdempotent:
					blocked = false
				case CallDurable:
					call.DurableMu.Lock()
					blocked = call.DurableData == nil
					call.DurableMu.Unlock()
				}
			}
			if blocked {
				running = append(running, RunningCall{Call: call.Call, Label: call.Label})
			}
		}
	}
	if len(running) > 0 {
		sort.Slice(running, func(i, j int) bool { return running[i].Call < running[j].Call })
		return nil, &Refusal{Kind: RefusalRunning, Running: running}
	}

	// Build prototype pointer -> index lookup and serialize VM state.
	protoIndex := make(map[uintptr]int, len(vm.Protos))
	for i, p := range vm.Protos {
		if p != nil {
			protoIndex[uintptr(unsafe.Pointer(p))] = i
		}
	}
	state, err := encodeVMState(vm, protoIndex)
	if err != nil {
		return nil, &Refusal{Kind: RefusalOther, Message: err.Error()}
	}
	stHash, err := stateHash(state)
	if err != nil {
		return nil, &Refusal{Kind: RefusalOther, Message: err.Error()}
	}

	// Encode metadata, falling back to flat wire format when deeply nested or non-UTF8.
	var metaJSON any
	var metaData any
	if vm.Host != nil && vm.Host.Run != nil {
		vm.Host.Run.UpdateMetadata(func(m *Data) {
			deep := nestedPast(m, flatMetadataDepth)
			if deep {
				metaJSON = nil
			} else {
				metaJSON = m.ToJSON()
			}
			if deep || !wellFormed(m) {
				metaData = encodeData(m)
			}
		})
	}

	// Assemble snapshot header with source, limits, budget, base, and state hash.
	header := buildSnapshotHeader(vm, c, metaJSON, metaData, stHash)
	return &Snapshot{
		Data: map[string]any{
			"format": float64(Format),
			"header": header,
			"state":  state,
		},
	}, nil
}

func buildSnapshotHeader(vm *VM, c *Capture, metaJSON, metaData any, stHash string) map[string]any {
	// Populate source metadata, omitting default JS/lineOffset fields for compactness.
	source := map[string]any{
		"code":     c.Code,
		"hash":     hashHex([]byte(c.Code)),
		"bytecode": BytecodeHash(c.Program),
	}
	if c.TypeScript {
		source["typescript"] = true
	}
	if vm.LineOffset > 0 {
		source["lineOffset"] = float64(vm.LineOffset)
	}

	// Populate limits and budget sections.
	limits := map[string]any{
		"timeoutMs":      optUint64JSON(vm.Limits.TimeoutMS),
		"maxOutputBytes": optUint64JSON(vm.Limits.MaxOutputBytes),
	}
	budget := map[string]any{
		"activeMs": float64(c.Active.Milliseconds()),
		"activeUs": float64(c.Active.Microseconds()),
	}
	if vm.Limits.MaxHeapBytes != nil {
		limits["maxHeapBytes"] = float64(*vm.Limits.MaxHeapBytes)
	}
	if vm.Limits.Clock == ClockThreadCPU {
		limits["clock"] = "threadCpu"
		budget["totalUs"] = float64(c.Carried.Total.Microseconds())
		budget["waitedUs"] = float64(c.Carried.Waited.Microseconds())
	}
	if vm.Limits.SliceMS != nil {
		limits["sliceMs"] = float64(*vm.Limits.SliceMS)
		budget["stretchUs"] = float64(c.Carried.Stretch.Microseconds())
		if vm.Limits.Clock == ClockThreadCPU {
			budget["stretchTotalUs"] = float64(c.Carried.StretchTotal.Microseconds())
		}
	}
	if vm.Limits.MaxValueDepth != nil {
		limits["maxValueDepth"] = float64(*vm.Limits.MaxValueDepth)
	}
	if vm.Limits.MaxSteps != nil {
		limits["maxSteps"] = float64(*vm.Limits.MaxSteps)
		budget["stepsUsed"] = float64(vm.StepsUsed)
	}

	var globals []GlobalBinding
	var scopes []string
	var bootDigest string
	var runID any
	if vm.Host != nil {
		globals = vm.Host.Globals
		scopes = vm.Host.ScopeIDs
		bootDigest = vm.Host.BootDigest
		if vm.Host.Run != nil && vm.Host.Run.ID != "" {
			runID = vm.Host.Run.ID
		}
	}
	return map[string]any{
		"build":        BuildID(),
		"hosts":        HostsIDWith(globals, scopes, bootDigest),
		"runId":        runID,
		"metadata":     metaJSON,
		"metadataData": metaData,
		"source":       source,
		"limits":       limits,
		"budget":       budget,
		"base":         vm.SnapshotBase.toJSON(),
		"state":        stHash,
	}
}

func optUint64JSON(p *uint64) any {
	if p == nil {
		return nil
	}
	return float64(*p)
}

// Restored contains the validated header metadata of a Snapshot ready to resume.
type Restored struct {
	Code       string
	TypeScript bool
	LineOffset uint32
	RunID      string
	HasRunID   bool
	Metadata   Data
	Hosts      string
	Limits     Limits
	Steps      uint64
	Active     time.Duration
	Carried    Carried
}

// Header validates a Snapshot's format, build ID, source hash, state hash, and limits,
// returning the decoded Restored header metadata.
func Header(snapshot *Snapshot) (*Restored, error) {
	if snapshot == nil || snapshot.Data == nil {
		return nil, invalidSnapshot("snapshot is empty.")
	}
	s := snapshot.Data

	// Check format version and build compatibility.
	fmtVal, err := asUint64(s["format"])
	if err != nil || fmtVal != Format {
		return nil, invalidSnapshot("its format is unknown.")
	}
	headerMap, err := asMap(s["header"])
	if err != nil {
		return nil, invalidSnapshot("missing header.")
	}
	build, _ := headerMap["build"].(string)
	expectedBuild := BuildID()
	if build != expectedBuild {
		return nil, &SnapshotError{
			Message: fmt.Sprintf(
				"This state was saved by another isojs build (%s); this runtime is %s, so it can't resume it.",
				build, expectedBuild,
			),
		}
	}

	// Verify source hash, TypeScript flag, line offset, and state integrity hash.
	sourceMap, err := asMap(headerMap["source"])
	if err != nil {
		return nil, invalidSnapshot("missing source.")
	}
	code, ok := sourceMap["code"].(string)
	if !ok {
		return nil, invalidSnapshot("missing source code.")
	}
	if srcHash, _ := sourceMap["hash"].(string); srcHash != hashHex([]byte(code)) {
		return nil, &SnapshotError{Message: "Source main does not match its hash."}
	}
	typescript := false
	if rawTS, exists := sourceMap["typescript"]; exists {
		tsBool, ok := rawTS.(bool)
		if !ok {
			return nil, invalidSnapshot("the source's typescript flag is invalid.")
		}
		typescript = tsBool
	}
	var lineOffset uint32
	if rawLO, exists := sourceMap["lineOffset"]; exists && rawLO != nil {
		n, err := asUint64(rawLO)
		if err != nil || n > math.MaxUint32 {
			return nil, invalidSnapshot("the source's lineOffset is invalid.")
		}
		lineOffset = uint32(n)
	}
	stateVal, err := fieldOf(s, "state")
	if err != nil {
		return nil, err
	}
	computedStateHash, err := stateHash(stateVal)
	if err != nil {
		return nil, err
	}
	if expectedStateHash, _ := headerMap["state"].(string); expectedStateHash != computedStateHash {
		return nil, invalidSnapshot("its state does not match its hash.")
	}

	// Decode limits, budgets, run ID, and metadata.
	return decodeRestoredFields(headerMap, code, typescript, lineOffset)
}

func decodeRestoredFields(headerMap map[string]any, code string, typescript bool, lineOffset uint32) (*Restored, error) {
	limitsMap, err := asMap(headerMap["limits"])
	if err != nil {
		return nil, invalidSnapshot("missing limits.")
	}
	budgetMap, err := asMap(headerMap["budget"])
	if err != nil {
		return nil, invalidSnapshot("missing budget.")
	}
	hosts, ok := headerMap["hosts"].(string)
	if !ok {
		return nil, invalidSnapshot("missing hosts digest.")
	}

	// Parse optional limits and validate maxValueDepth bounds.
	lim := Limits{
		TimeoutMS:      optUint64Field(limitsMap, "timeoutMs"),
		MaxOutputBytes: optUint64Field(limitsMap, "maxOutputBytes"),
		MaxHeapBytes:   optUint64Field(limitsMap, "maxHeapBytes"),
		SliceMS:        optUint64Field(limitsMap, "sliceMs"),
		MaxSteps:       optUint64Field(limitsMap, "maxSteps"),
	}
	if clk, _ := limitsMap["clock"].(string); clk == "threadCpu" {
		lim.Clock = ClockThreadCPU
	}
	if rawDepth, exists := limitsMap["maxValueDepth"]; exists && rawDepth != nil {
		d, err := asUint64(rawDepth)
		if err != nil || d < 1 || d > MaxValueDepthLimit {
			return nil, invalidSnapshot("the value depth is out of range.")
		}
		lim.MaxValueDepth = &d
	}

	// Parse metadata (preferring flat metadataData when present) and carried budgets.
	var meta Data
	if rawMD, exists := headerMap["metadataData"]; exists && rawMD != nil {
		meta, err = decodeData(rawMD)
		if err != nil {
			return nil, err
		}
	} else {
		meta = DataFromJSON(headerMap["metadata"])
	}
	runID, hasRunID := headerMap["runId"].(string)

	usDur := func(name string) time.Duration {
		if v := optUint64Field(budgetMap, name); v != nil {
			return time.Duration(*v) * time.Microsecond
		}
		return 0
	}
	var active time.Duration
	if activeUs := optUint64Field(budgetMap, "activeUs"); activeUs != nil {
		active = time.Duration(*activeUs) * time.Microsecond
	} else {
		ms := uint64(0)
		if activeMs := optUint64Field(budgetMap, "activeMs"); activeMs != nil {
			ms = *activeMs
		}
		active = time.Duration(ms) * time.Millisecond
		if stretch := usDur("stretchUs"); stretch > active {
			active = stretch
		}
	}
	var steps uint64
	if s := optUint64Field(budgetMap, "stepsUsed"); s != nil {
		steps = *s
	}
	return &Restored{
		Code:       code,
		TypeScript: typescript,
		LineOffset: lineOffset,
		RunID:      runID,
		HasRunID:   hasRunID,
		Metadata:   meta,
		Hosts:      hosts,
		Limits:     lim,
		Steps:      steps,
		Active:     active,
		Carried: Carried{
			Stretch:      usDur("stretchUs"),
			StretchTotal: usDur("stretchTotalUs"),
			Total:        usDur("totalUs"),
			Waited:       usDur("waitedUs"),
		},
	}, nil
}

func optUint64Field(m map[string]any, name string) *uint64 {
	raw, exists := m[name]
	if !exists || raw == nil {
		return nil
	}
	n, err := asUint64(raw)
	if err != nil {
		return nil
	}
	return &n
}

// Restore populates a fresh vm with the saved state from snapshot, verifying that
// the compiled program bytecode hash and built-in base match.
func Restore(vm *VM, snapshot *Snapshot, programHash string) error {
	if vm == nil || snapshot == nil || snapshot.Data == nil {
		return invalidSnapshot("nil VM or snapshot.")
	}

	// Verify bytecode hash and built-in base counts against the fresh VM.
	headerMap, err := asMap(snapshot.Data["header"])
	if err != nil {
		return invalidSnapshot("missing header.")
	}
	sourceMap, err := asMap(headerMap["source"])
	if err != nil {
		return invalidSnapshot("missing source.")
	}
	if bc, _ := sourceMap["bytecode"].(string); bc != programHash {
		return &SnapshotError{
			Message: "Source main compiles to other bytecode in this build, so it can't resume.",
		}
	}
	baseArr, err := asSlice(headerMap["base"])
	if err != nil || len(baseArr) != 5 {
		return invalidSnapshot("malformed base.")
	}
	base, err := decodeBase(baseArr)
	if err != nil {
		return err
	}
	if base != vm.SnapshotBase {
		return invalidSnapshot("the state's built-ins do not match this runtime's.")
	}
	st, err := asMap(snapshot.Data["state"])
	if err != nil {
		return invalidSnapshot("missing state.")
	}

	// Restore strings, atoms, cells, heap objects, execution tables, and host restarts.
	return decodeVMState(vm, st, base)
}

func decodeBase(arr []any) (Base, error) {
	// Parse the 5 base counts: [heap, bufs, atoms, cells, functions].
	var nums [5]int
	for i := range 5 {
		n, err := asUint64(arr[i])
		if err != nil {
			return Base{}, err
		}
		nums[i] = int(n)
	}
	return Base{
		Heap:      nums[0],
		Bufs:      nums[1],
		Atoms:     nums[2],
		Cells:     nums[3],
		Functions: nums[4],
	}, nil
}

// RestartCalls restarts all queued host calls in the order they were in flight.
func RestartCalls(vm *VM) {
	if vm == nil || vm.Host == nil || len(vm.Host.Restarts) == 0 {
		return
	}
	// Drain queued restarts in FIFO order and invoke the host restart hook if configured.
	restarts := vm.Host.Restarts
	vm.Host.Restarts = nil
	for _, r := range restarts {
		if vm.Host.OnRestart != nil {
			vm.Host.OnRestart(vm, r)
		} else {
			vm.Host.Restarted = append(vm.Host.Restarted, r)
		}
	}
}

func encodeVMState(vm *VM, protoIndex map[uintptr]int) (map[string]any, error) {
	// Capture strings and atoms added after SnapshotBase.
	base := vm.SnapshotBase
	texts, atoms := vm.Atoms.SaveFrom(base.Bufs, base.Atoms)
	encodedStrings := make([]any, len(texts))
	for i, t := range texts {
		if t.Builtin {
			encodedStrings[i] = []any{t.Text, t.Builder, true}
		} else {
			encodedStrings[i] = []any{t.Text, t.Builder}
		}
	}

	// Diff base heap objects against the immutable boot-image heap (when present) or the
	// cached bare-VM baseline, avoiding a full VM clone on every capture.
	var bootObjs []Obj
	var bareBase []map[string]any
	if vm.Host != nil && vm.Host.BootImage != nil {
		bootObjs = vm.Host.BootImage.HeapObjs
	} else {
		initBareBaseline()
		bareBase = cachedBareBase
	}

	var changed []any
	baseLimit := base.Heap
	if baseLimit > len(vm.Heap.Objs) {
		baseLimit = len(vm.Heap.Objs)
	}
	for id := range baseLimit {
		now, err := encodeObj(&vm.Heap.Objs[id], protoIndex)
		if err != nil {
			return nil, err
		}
		if bootObjs != nil {
			if id < len(bootObjs) {
				orig, _ := encodeObj(&bootObjs[id], protoIndex)
				if jsonEqual(now, orig) {
					continue
				}
			}
		} else if id < len(bareBase) && jsonEqual(now, bareBase[id]) {
			continue
		}
		changed = append(changed, []any{float64(id), now})
	}
	if changed == nil {
		changed = []any{}
	}
	rest := make([]any, 0, len(vm.Heap.Objs)-baseLimit)
	for id := baseLimit; id < len(vm.Heap.Objs); id++ {
		enc, err := encodeObj(&vm.Heap.Objs[id], protoIndex)
		if err != nil {
			return nil, err
		}
		rest = append(rest, enc)
	}

	// Encode cells, call frames, and exception handlers.
	cellStart := base.Cells
	if cellStart > len(vm.Cells) {
		cellStart = len(vm.Cells)
	}
	cells := encodeSlots(vm.Cells[cellStart:])
	frames := make([]any, len(vm.Frames))
	for i, f := range vm.Frames {
		enc, err := encodeFrame(f, protoIndex)
		if err != nil {
			return nil, err
		}
		frames[i] = enc
	}
	handlers := make([]any, len(vm.Handlers))
	for i, h := range vm.Handlers {
		handlers[i] = []any{float64(h.FrameIdx), float64(h.CatchPC), float64(h.StackTop)}
	}

	// Encode globalMap in deterministic atom order, followed by inbox, jobs, and coroutines.
	gmKeys := make([]Atom, 0, len(vm.GlobalMap))
	for k := range vm.GlobalMap {
		gmKeys = append(gmKeys, k)
	}
	sort.Slice(gmKeys, func(i, j int) bool { return gmKeys[i] < gmKeys[j] })
	globalMap := make([]any, len(gmKeys))
	for i, k := range gmKeys {
		globalMap[i] = []any{float64(k), encodeVal(vm.GlobalMap[k])}
	}

	// Encode pending inbox settlements, microtask jobs, and suspended coroutines.
	inbox := make([]any, len(vm.Inbox))
	for i := range vm.Inbox {
		inbox[i] = encodeSettlement(vm.Inbox[i].Promise, &vm.Inbox[i].Settlement)
	}
	jobs := make([]any, len(vm.Jobs))
	for i, j := range vm.Jobs {
		jobs[i] = []any{encodeVal(j.Callee), encodeVal(j.This), encodeVals(j.Args)}
	}
	coroutines := make([]any, len(vm.Coroutines))
	for i, co := range vm.Coroutines {
		enc, err := encodeSavedFrame(co.Saved, protoIndex)
		if err != nil {
			return nil, err
		}
		coroutines[i] = []any{float64(co.ID), enc}
	}

	// Assemble the state map with optional session, bootCells, and modules sections.
	state := map[string]any{
		"strings":      encodedStrings,
		"atoms":        encodeStringSlice(atoms),
		"cells":        cells,
		"changed":      changed,
		"heap":         rest,
		"stack":        encodeSlots(vm.Stack),
		"frames":       frames,
		"handlers":     handlers,
		"globals":      encodeVals(vm.Globals),
		"code":         float64(len(vm.Protos)),
		"globalMap":    globalMap,
		"jobs":         jobs,
		"inbox":        inbox,
		"coroutines":   coroutines,
		"logs":         encodeStringSlice(vm.Logs),
		"console":      encodeConsole(vm.Console),
		"rng":          strconv.FormatUint(vm.RNG, 10),
		"arraysWalked": vm.ArraysWalked,
		"lazyBuiltins": encodeUint32Slice(vm.LazyBuiltins),
		"host":         encodeHostState(vm),
	}
	if vm.Session != nil {
		var exp any
		if vm.Session.Exports != nil {
			exp = encodeVal(*vm.Session.Exports)
		}
		state["session"] = map[string]any{"exports": exp}
	}
	if base.Cells > 0 {
		state["bootCells"] = encodeSlots(vm.Cells[:cellStart])
	}
	if vm.LoadedCode != nil && len(vm.LoadedCode.Sources) > 0 {
		srcs := make([]any, len(vm.LoadedCode.Sources))
		for i, src := range vm.LoadedCode.Sources {
			if src.LineOffset > 0 {
				srcs[i] = []any{src.Name, src.Code, src.TypeScript, float64(src.LineOffset)}
			} else if src.TypeScript {
				srcs[i] = []any{src.Name, src.Code, true}
			} else {
				srcs[i] = []any{src.Name, src.Code}
			}
		}
		state["modules"] = map[string]any{
			"sources": srcs,
			"loads":   encodeUint32Slice(vm.LoadedCode.Loads),
		}
	}
	return state, nil
}

func decodeVMState(vm *VM, st map[string]any, base Base) error {
	// 1. Restore strings and atoms first since values reference them by index.
	rawStrings, err := asSlice(st["strings"])
	if err != nil {
		return err
	}
	texts := make([]SavedStr, len(rawStrings))
	for i, item := range rawStrings {
		arr, err := asSlice(item)
		if err != nil || len(arr) < 2 {
			return invalidSnapshot("malformed string entry.")
		}
		text, ok1 := arr[0].(string)
		builder, ok2 := arr[1].(bool)
		if !ok1 || !ok2 {
			return invalidSnapshot("malformed string entry fields.")
		}
		builtin := false
		if len(arr) >= 3 {
			b, ok := arr[2].(bool)
			if !ok {
				return invalidSnapshot("malformed string builtin flag.")
			}
			builtin = b
		}
		texts[i] = SavedStr{Text: text, Builder: builder, Builtin: builtin}
	}
	rawAtoms, err := asSlice(st["atoms"])
	if err != nil {
		return err
	}
	atoms := make([]string, len(rawAtoms))
	for i, item := range rawAtoms {
		s, ok := item.(string)
		if !ok {
			return invalidSnapshot("malformed atom entry.")
		}
		atoms[i] = s
	}
	vm.Atoms.RestoreFrom(base.Bufs, base.Atoms, texts, atoms)

	// 2. Restore cells (including optional bootCells) and heap objects.
	var cells []Slot
	if rawBootCells, exists := st["bootCells"]; exists && rawBootCells != nil {
		bc, err := decodeSlots(rawBootCells)
		if err != nil {
			return err
		}
		cells = append(cells, bc...)
	} else if base.Cells <= len(vm.Cells) {
		cells = append(cells, vm.Cells[:base.Cells]...)
	}
	restCells, err := decodeSlots(st["cells"])
	if err != nil {
		return err
	}
	vm.Cells = append(cells, restCells...)

	// 3. Apply changed base heap objects and append newly allocated objects.
	rawChanged, err := asSlice(st["changed"])
	if err != nil {
		return err
	}
	for _, entry := range rawChanged {
		pair, err := asSlice(entry)
		if err != nil || len(pair) != 2 {
			return invalidSnapshot("malformed changed object entry.")
		}
		id, err := asUint64(pair[0])
		if err != nil || id >= uint64(len(vm.Heap.Objs)) {
			return invalidSnapshot("changed object id out of range.")
		}
		obj, err := decodeObj(vm, pair[1])
		if err != nil {
			return err
		}
		vm.Heap.Objs[id] = obj
	}
	rawHeap, err := asSlice(st["heap"])
	if err != nil {
		return err
	}
	vm.Heap.Objs = vm.Heap.Objs[:base.Heap]
	vm.Heap.Marks = nil
	for _, item := range rawHeap {
		obj, err := decodeObj(vm, item)
		if err != nil {
			return err
		}
		vm.Heap.Alloc(obj)
	}

	// Validate weak collections do not reference Namespace objects as keys.
	for i := range vm.Heap.Objs {
		o := &vm.Heap.Objs[i]
		if (o.Kind == KindWeakMap || o.Kind == KindWeakSet) && o.Map != nil {
			for _, e := range o.Map.Entries {
				if e.Key.Kind == ValObj && int(e.Key.U32) < len(vm.Heap.Objs) {
					if vm.Heap.Objs[e.Key.U32].Kind == KindNamespace {
						return invalidSnapshot("weak collection cannot contain a namespace key.")
					}
				}
			}
		}
	}

	// 4. Restore stack, frames, handlers, globals, globalMap, jobs, inbox, logs, and host state.
	return decodeExecutionTables(vm, st)
}

func decodeExecutionTables(vm *VM, st map[string]any) error {
	// Restore stack, call frames, and exception handlers.
	stack, err := decodeSlots(st["stack"])
	if err != nil {
		return err
	}
	vm.Stack = stack

	rawFrames, err := asSlice(st["frames"])
	if err != nil {
		return err
	}
	vm.Frames = make([]*Frame, len(rawFrames))
	for i, item := range rawFrames {
		f, err := decodeFrame(vm, item)
		if err != nil {
			return err
		}
		vm.Frames[i] = f
	}

	rawHandlers, err := asSlice(st["handlers"])
	if err != nil {
		return err
	}
	vm.Handlers = make([]Handler, len(rawHandlers))
	for i, item := range rawHandlers {
		arr, err := asSlice(item)
		if err != nil || len(arr) != 3 {
			return invalidSnapshot("malformed handler.")
		}
		fIdx, err := asUint64(arr[0])
		if err != nil {
			return err
		}
		pc, err := asUint64(arr[1])
		if err != nil {
			return err
		}
		top, err := asUint64(arr[2])
		if err != nil {
			return err
		}
		vm.Handlers[i] = Handler{FrameIdx: uint32(fIdx), CatchPC: uint32(pc), StackTop: uint32(top)}
	}

	// Restore globals, globalMap, jobs, inbox, coroutines, logs, console, RNG, and host restarts.
	globals, err := decodeVals(st["globals"])
	if err != nil {
		return err
	}
	vm.Globals = globals

	rawGM, err := asSlice(st["globalMap"])
	if err != nil {
		return err
	}
	vm.GlobalMap = make(map[Atom]Value, len(rawGM))
	for _, item := range rawGM {
		pair, err := asSlice(item)
		if err != nil || len(pair) != 2 {
			return invalidSnapshot("malformed globalMap entry.")
		}
		k, err := asUint64(pair[0])
		if err != nil {
			return err
		}
		v, err := decodeVal(pair[1])
		if err != nil {
			return err
		}
		vm.GlobalMap[Atom(k)] = v
	}

	rawJobs, err := asSlice(st["jobs"])
	if err != nil {
		return err
	}
	vm.Jobs = make([]Job, len(rawJobs))
	for i, item := range rawJobs {
		arr, err := asSlice(item)
		if err != nil || len(arr) != 3 {
			return invalidSnapshot("malformed job.")
		}
		callee, err := decodeVal(arr[0])
		if err != nil {
			return err
		}
		thisVal, err := decodeVal(arr[1])
		if err != nil {
			return err
		}
		args, err := decodeVals(arr[2])
		if err != nil {
			return err
		}
		vm.Jobs[i] = Job{Callee: callee, This: thisVal, Args: args}
	}

	rawInbox, err := asSlice(st["inbox"])
	if err != nil {
		return err
	}
	vm.Inbox = make([]InboxEntry, len(rawInbox))
	for i, item := range rawInbox {
		entry, err := decodeSettlement(item)
		if err != nil {
			return err
		}
		vm.Inbox[i] = entry
	}

	if rawCo, exists := st["coroutines"]; exists && rawCo != nil {
		if err := decodeCoroutines(vm, rawCo); err != nil {
			return err
		}
	}

	if rawLogs, err := asSlice(st["logs"]); err == nil {
		logs := make([]string, len(rawLogs))
		for i, item := range rawLogs {
			s, _ := item.(string)
			logs[i] = s
		}
		vm.Logs = logs
	}
	if rngStr, ok := st["rng"].(string); ok {
		if rng, err := strconv.ParseUint(rngStr, 10, 64); err == nil {
			vm.RNG = rng
		}
	}
	if aw, ok := st["arraysWalked"].(bool); ok {
		vm.ArraysWalked = aw
	}

	// Restore console state, lazily initialized built-ins, session exports, and loaded modules.
	console, err := decodeConsole(st["console"])
	if err != nil {
		return err
	}
	vm.Console = console
	if rawLazy, exists := st["lazyBuiltins"]; exists && rawLazy != nil {
		lazy, err := decodeUint32Slice(rawLazy)
		if err != nil {
			return err
		}
		vm.LazyBuiltins = lazy
	}
	if rawSession, exists := st["session"]; exists && rawSession != nil {
		session, err := decodeSession(rawSession)
		if err != nil {
			return err
		}
		vm.Session = session
	}
	if rawModules, exists := st["modules"]; exists && rawModules != nil {
		if err := decodeModules(vm, rawModules); err != nil {
			return err
		}
	}
	if rawHost, exists := st["host"]; exists && rawHost != nil {
		if err := decodeHostState(vm, rawHost); err != nil {
			return err
		}
	}
	return nil
}

func encodeSlots(slots []Slot) []any {
	out := make([]any, len(slots))
	for i, s := range slots {
		out[i] = encodeVal(s.Get())
	}
	return out
}

func decodeSlots(j any) ([]Slot, error) {
	// Decode a JSON array of Values into Slots.
	vals, err := decodeVals(j)
	if err != nil {
		return nil, err
	}
	out := make([]Slot, len(vals))
	for i, v := range vals {
		out[i] = Slot{Val: v}
	}
	return out, nil
}

func encodeStringSlice(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

func encodeUint32Slice(items []uint32) []any {
	out := make([]any, len(items))
	for i, n := range items {
		out[i] = float64(n)
	}
	return out
}

func decodeUint32Slice(j any) ([]uint32, error) {
	// Decode a JSON array of unsigned integers that must fit in 32 bits.
	arr, err := asSlice(j)
	if err != nil {
		return nil, err
	}
	out := make([]uint32, len(arr))
	for i, item := range arr {
		n, err := asUint64(item)
		if err != nil || n > math.MaxUint32 {
			return nil, invalidSnapshot("expected a 32-bit unsigned integer.")
		}
		out[i] = uint32(n)
	}
	return out, nil
}

// encodeConsole emits console counters and timers using JSON-native values so the
// state can be hashed and restored without a bytes round-trip.
func encodeConsole(c *ConsoleState) any {
	// Encode nil console as JSON null; otherwise convert counts and timers to JSON-safe values.
	if c == nil {
		return nil
	}
	counts := make(map[string]any, len(c.Counts))
	for k, n := range c.Counts {
		counts[k] = float64(n)
	}
	timers := make(map[string]any, len(c.Timers))
	for k, ms := range c.Timers {
		timers[k] = encodeNum(ms)
	}
	return map[string]any{
		"counts": counts,
		"timers": timers,
		"indent": float64(c.Indent),
	}
}

func decodeConsole(j any) (*ConsoleState, error) {
	// A missing or null console section means the console was never used.
	if j == nil {
		return nil, nil
	}
	m, err := asMap(j)
	if err != nil {
		return nil, err
	}
	c := &ConsoleState{
		Counts: make(map[string]uint32),
		Timers: make(map[string]float64),
	}
	if rawCounts, exists := m["counts"]; exists && rawCounts != nil {
		counts, err := asMap(rawCounts)
		if err != nil {
			return nil, err
		}
		for k, v := range counts {
			n, err := asUint64(v)
			if err != nil || n > math.MaxUint32 {
				return nil, invalidSnapshot("malformed console count.")
			}
			c.Counts[k] = uint32(n)
		}
	}
	if rawTimers, exists := m["timers"]; exists && rawTimers != nil {
		timers, err := asMap(rawTimers)
		if err != nil {
			return nil, err
		}
		for k, v := range timers {
			ms, err := decodeNum(v)
			if err != nil {
				return nil, err
			}
			c.Timers[k] = ms
		}
	}
	if rawIndent, exists := m["indent"]; exists && rawIndent != nil {
		n, err := asUint64(rawIndent)
		if err != nil || n > math.MaxUint32 {
			return nil, invalidSnapshot("malformed console indent.")
		}
		c.Indent = uint32(n)
	}
	return c, nil
}

func decodeSession(j any) (*SessionState, error) {
	// Decode {"exports": value|null}; null exports leave the pointer unset.
	m, err := asMap(j)
	if err != nil {
		return nil, err
	}
	session := &SessionState{}
	if rawExp := m["exports"]; rawExp != nil {
		v, err := decodeVal(rawExp)
		if err != nil {
			return nil, err
		}
		session.Exports = &v
	}
	return session, nil
}

func decodeModules(vm *VM, j any) error {
	// Decode {"sources": [[name, code, ts?, lineOffset?]...], "loads": [...]}.
	m, err := asMap(j)
	if err != nil {
		return err
	}
	rawSources, err := asSlice(m["sources"])
	if err != nil {
		return err
	}

	// Rebuild each loaded module source entry, preserving existing pointers when identical.
	var existing []*ModuleSource
	if vm.LoadedCode != nil {
		existing = vm.LoadedCode.Sources
	}
	sources := make([]*ModuleSource, len(rawSources))
	for i, item := range rawSources {
		arr, err := asSlice(item)
		if err != nil || len(arr) < 2 {
			return invalidSnapshot("malformed module source.")
		}
		name, ok1 := arr[0].(string)
		code, ok2 := arr[1].(string)
		if !ok1 || !ok2 {
			return invalidSnapshot("malformed module source fields.")
		}
		src := &ModuleSource{Name: name, Code: code}
		if len(arr) >= 3 {
			ts, ok := arr[2].(bool)
			if !ok {
				return invalidSnapshot("malformed module typescript flag.")
			}
			src.TypeScript = ts
		}
		if len(arr) >= 4 {
			n, err := asUint64(arr[3])
			if err != nil || n > math.MaxUint32 {
				return invalidSnapshot("malformed module lineOffset.")
			}
			src.LineOffset = uint32(n)
		}
		// Reuse identical sources already loaded (e.g. from a boot image) so they stay shared.
		if i < len(existing) && existing[i] != nil && *existing[i] == *src {
			src = existing[i]
		}
		sources[i] = src
	}
	var loads []uint32
	if rawLoads, exists := m["loads"]; exists && rawLoads != nil {
		loads, err = decodeUint32Slice(rawLoads)
		if err != nil {
			return err
		}
	}
	vm.LoadedCode = &LoadedCodeState{Sources: sources, Loads: loads}
	return nil
}

func encodeFrame(f *Frame, protoIndex map[uintptr]int) (any, error) {
	if f == nil {
		return nil, nil
	}
	pIdx := -1
	if f.Func != nil {
		if idx, ok := protoIndex[uintptr(unsafe.Pointer(f.Func))]; ok {
			pIdx = idx
		}
	}
	return map[string]any{
		"proto":  float64(pIdx),
		"pc":     float64(f.PC),
		"base":   float64(f.Base),
		"upvals": encodeUint32Slice(f.Upvals),
		"this":   encodeVal(f.This),
	}, nil
}

func decodeFrame(vm *VM, j any) (*Frame, error) {
	if j == nil {
		return nil, nil
	}
	// Extract prototype index, pc, base, upvals, and receiver.
	m, err := asMap(j)
	if err != nil {
		return nil, err
	}
	pc, err := asUint64(m["pc"])
	if err != nil {
		return nil, err
	}
	base, err := asUint64(m["base"])
	if err != nil {
		return nil, err
	}
	thisVal, err := decodeVal(m["this"])
	if err != nil {
		return nil, err
	}

	var proto *FuncProto
	if pIdx, err := asUint64(m["proto"]); err == nil && pIdx < uint64(len(vm.Protos)) {
		proto = vm.Protos[pIdx]
	}
	var upvals []uint32
	if rawUp, err := asSlice(m["upvals"]); err == nil {
		upvals = make([]uint32, len(rawUp))
		for i, u := range rawUp {
			n, err := asUint64(u)
			if err != nil {
				return nil, err
			}
			upvals[i] = uint32(n)
		}
	}
	return &Frame{
		Func:   proto,
		PC:     uint32(pc),
		Base:   uint32(base),
		Upvals: upvals,
		This:   thisVal,
	}, nil
}

func encodeSavedFrame(sf *SavedFrame, protoIndex map[uintptr]int) (any, error) {
	if sf == nil {
		return nil, nil
	}
	f, err := encodeFrame(sf.Frame, protoIndex)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"frame": f,
		"stack": encodeVals(sf.Stack),
	}, nil
}

func decodeSavedFrame(vm *VM, j any) (*SavedFrame, error) {
	if j == nil {
		return nil, nil
	}
	// Extract the suspended frame and its saved operand stack.
	m, err := asMap(j)
	if err != nil {
		return nil, err
	}
	frame, err := decodeFrame(vm, m["frame"])
	if err != nil {
		return nil, err
	}
	stack, err := decodeVals(m["stack"])
	if err != nil {
		return nil, err
	}
	return &SavedFrame{Frame: frame, Stack: stack}, nil
}

func decodeCoroutines(vm *VM, j any) error {
	// Decode [[id, savedFrame|null], ...] coroutine entries.
	rawCo, err := asSlice(j)
	if err != nil {
		return err
	}
	vm.Coroutines = make([]Coroutine, len(rawCo))
	for i, item := range rawCo {
		pair, err := asSlice(item)
		if err != nil || len(pair) != 2 {
			return invalidSnapshot("malformed coroutine.")
		}
		id, err := asUint64(pair[0])
		if err != nil || id > math.MaxUint32 {
			return invalidSnapshot("malformed coroutine id.")
		}
		saved, err := decodeSavedFrame(vm, pair[1])
		if err != nil {
			return err
		}
		vm.Coroutines[i] = Coroutine{ID: uint32(id), Saved: saved}
	}
	return nil
}

func encodeObj(o *Obj, protoIndex map[uintptr]int) (map[string]any, error) {
	// Serialize prototype, ordered own properties, and kind-specific payload.
	var proto any
	if o.Proto != nil {
		proto = float64(*o.Proto)
	}
	props := make([]any, 0, len(o.PropOrder))
	for _, k := range o.PropOrder {
		slot := o.Props[k]
		props = append(props, []any{
			float64(k),
			encodeVal(slot.Value),
			slot.Enumerable,
			slot.Writable,
			slot.Configurable,
		})
	}
	m := map[string]any{
		"proto": proto,
		"kind":  float64(o.Kind),
		"props": props,
	}
	switch o.Kind {
	case KindArray:
		m["array"] = encodeVals(o.Array)
	case KindNative:
		m["native"] = o.NativeName
	case KindClosure:
		if o.Closure != nil {
			pIdx := -1
			if o.Closure.Proto != nil {
				if idx, ok := protoIndex[uintptr(unsafe.Pointer(o.Closure.Proto))]; ok {
					pIdx = idx
				}
			}
			m["closure"] = map[string]any{
				"proto":  float64(pIdx),
				"upvals": encodeUint32Slice(o.Closure.Upvals),
				"this":   encodeVal(o.Closure.This),
				"home":   encodeVal(o.Closure.Home),
				"fields": encodeVal(o.Closure.Fields),
			}
		}
	case KindMap, KindSet, KindWeakMap, KindWeakSet:
		if o.Map != nil {
			entries := make([]any, len(o.Map.Entries))
			for i, e := range o.Map.Entries {
				entries[i] = []any{encodeVal(e.Key), encodeVal(e.Val)}
			}
			m["map"] = entries
		}
	case KindRegExp:
		if o.RegExp != nil {
			m["regexp"] = []any{o.RegExp.Source, o.RegExp.Flags}
		}
	case KindDate:
		m["date"] = encodeNum(o.DateMS)
	case KindURL:
		m["url"] = o.URLHref
	case KindHeaders:
		m["headers"] = encodePairs(o.Headers)
	case KindTypedArray:
		if o.TypedArr != nil {
			m["typedArray"] = map[string]any{
				"kind":   float64(o.TypedArr.Kind),
				"offset": float64(o.TypedArr.Offset),
				"length": float64(o.TypedArr.Length),
				"buf":    hex.EncodeToString(o.TypedArr.Buf.CopyBytes()),
			}
		}
	case KindArrayBuffer:
		m["buf"] = hex.EncodeToString(o.ArrayBuf)
	case KindError:
		m["error"] = []any{o.ErrorName, o.ErrorMsg}
	case KindBound:
		if o.Bound != nil {
			m["bound"] = map[string]any{
				"target": encodeVal(o.Bound.Target),
				"this":   encodeVal(o.Bound.This),
				"args":   encodeVals(o.Bound.Args),
			}
		}
	case KindPromise:
		if o.Promise != nil {
			reactions := make([]any, len(o.Promise.Reactions))
			for i, r := range o.Promise.Reactions {
				reactions[i] = []any{float64(r.Promise), encodeVal(r.Handler), float64(r.Kind)}
			}
			var thrown any
			if t := o.Promise.Thrown; t != nil {
				thrown = map[string]any{
					"offset": float64(t.Offset),
					"trace":  t.Trace,
					"source": float64(t.Source),
				}
			}
			m["promise"] = map[string]any{
				"state":     float64(o.Promise.State),
				"result":    encodeVal(o.Promise.Result),
				"reactions": reactions,
				"thrown":    thrown,
			}
		}
	case KindGenerator:
		if o.Generator != nil {
			frame, err := encodeSavedFrame(o.Generator.Frame, protoIndex)
			if err != nil {
				return nil, err
			}
			m["generator"] = map[string]any{
				"frame": frame,
				"done":  o.Generator.Done,
			}
		}
	case KindNamespace:
		m["namespace"] = o.NamespaceID
	case KindHostFn:
		m["hostFn"] = float64(o.HostFnIdx)
	case KindBigIntObj:
		m["bigint"] = o.BigIntHex
	}
	return m, nil
}

func decodeObj(vm *VM, j any) (Obj, error) {
	// Reconstruct object prototype, kind, own properties, and kind payload.
	m, err := asMap(j)
	if err != nil {
		return Obj{}, err
	}
	kindNum, err := asUint64(m["kind"])
	if err != nil {
		return Obj{}, err
	}
	var proto *ID
	if m["proto"] != nil {
		p, err := asUint64(m["proto"])
		if err != nil {
			return Obj{}, err
		}
		id := ID(p)
		proto = &id
	}
	obj := NewObj(proto, ObjKind(kindNum))
	if rawProps, err := asSlice(m["props"]); err == nil {
		for _, item := range rawProps {
			arr, err := asSlice(item)
			if err != nil || len(arr) < 5 {
				return Obj{}, invalidSnapshot("malformed object property.")
			}
			k, err := asUint64(arr[0])
			if err != nil {
				return Obj{}, err
			}
			val, err := decodeVal(arr[1])
			if err != nil {
				return Obj{}, err
			}
			enum, _ := arr[2].(bool)
			writ, _ := arr[3].(bool)
			conf, _ := arr[4].(bool)
			obj.SetProp(Atom(k), PropSlot{
				Value:        val,
				Enumerable:   enum,
				Writable:     writ,
				Configurable: conf,
			})
		}
	}

	// Decode kind-specific payload.
	switch obj.Kind {
	case KindArray:
		vals, err := decodeVals(m["array"])
		if err != nil {
			return Obj{}, err
		}
		obj.Array = vals
	case KindNative:
		obj.NativeName, _ = m["native"].(string)
	case KindClosure:
		if rawClosure, exists := m["closure"]; exists && rawClosure != nil {
			cm, err := asMap(rawClosure)
			if err != nil {
				return Obj{}, err
			}
			var proto *FuncProto
			if pIdx, err := asUint64(cm["proto"]); err == nil && pIdx < uint64(len(vm.Protos)) {
				proto = vm.Protos[pIdx]
			}
			upvals, err := decodeUint32Slice(cm["upvals"])
			if err != nil {
				return Obj{}, err
			}
			thisVal, err := decodeVal(cm["this"])
			if err != nil {
				return Obj{}, err
			}
			home, err := decodeOptionalVal(cm, "home")
			if err != nil {
				return Obj{}, err
			}
			fields, err := decodeOptionalVal(cm, "fields")
			if err != nil {
				return Obj{}, err
			}
			obj.Closure = &Closure{Proto: proto, Upvals: upvals, This: thisVal, Home: home, Fields: fields}
		}
	case KindMap, KindSet, KindWeakMap, KindWeakSet:
		rawEntries, err := asSlice(m["map"])
		if err != nil {
			return Obj{}, err
		}
		entries := make([]OrderedEntry, len(rawEntries))
		for i, item := range rawEntries {
			pair, err := asSlice(item)
			if err != nil || len(pair) != 2 {
				return Obj{}, invalidSnapshot("malformed map entry.")
			}
			k, err := decodeVal(pair[0])
			if err != nil {
				return Obj{}, err
			}
			v, err := decodeVal(pair[1])
			if err != nil {
				return Obj{}, err
			}
			entries[i] = OrderedEntry{Key: k, Val: v}
		}
		obj.Map = &OrderedMap{
			Entries: entries,
			Weak:    obj.Kind == KindWeakMap || obj.Kind == KindWeakSet,
		}
	case KindRegExp:
		if arr, err := asSlice(m["regexp"]); err == nil && len(arr) == 2 {
			src, _ := arr[0].(string)
			flags, _ := arr[1].(string)
			obj.RegExp = &RegExpData{Source: src, Flags: flags}
		}
	case KindDate:
		n, err := decodeNum(m["date"])
		if err != nil {
			return Obj{}, err
		}
		obj.DateMS = n
	case KindURL:
		obj.URLHref, _ = m["url"].(string)
	case KindHeaders:
		pairs, err := decodePairs(m["headers"])
		if err != nil {
			return Obj{}, err
		}
		obj.Headers = pairs
	case KindTypedArray:
		if raw, exists := m["typedArray"]; exists && raw != nil {
			ta, err := decodeTypedArray(raw)
			if err != nil {
				return Obj{}, err
			}
			obj.TypedArr = ta
		}
	case KindArrayBuffer:
		raw, err := decodeHexString(m["buf"])
		if err != nil {
			return Obj{}, err
		}
		obj.ArrayBuf = raw
	case KindError:
		if arr, err := asSlice(m["error"]); err == nil && len(arr) == 2 {
			obj.ErrorName, _ = arr[0].(string)
			obj.ErrorMsg, _ = arr[1].(string)
		}
	case KindBound:
		if raw, exists := m["bound"]; exists && raw != nil {
			bound, err := decodeBound(raw)
			if err != nil {
				return Obj{}, err
			}
			obj.Bound = bound
		}
	case KindPromise:
		if raw, exists := m["promise"]; exists && raw != nil {
			p, err := decodePromise(raw)
			if err != nil {
				return Obj{}, err
			}
			obj.Promise = p
		}
	case KindGenerator:
		if raw, exists := m["generator"]; exists && raw != nil {
			gen, err := decodeGenerator(vm, raw)
			if err != nil {
				return Obj{}, err
			}
			obj.Generator = gen
		}
	case KindNamespace:
		obj.NamespaceID, _ = m["namespace"].(string)
	case KindHostFn:
		if n, err := asUint64(m["hostFn"]); err == nil {
			obj.HostFnIdx = uint32(n)
		}
	case KindBigIntObj:
		obj.BigIntHex, _ = m["bigint"].(string)
	}
	return obj, nil
}

// decodeOptionalVal decodes m[key], treating a missing key as undefined.
func decodeOptionalVal(m map[string]any, key string) (Value, error) {
	raw, exists := m[key]
	if !exists {
		return UndefValue(), nil
	}
	return decodeVal(raw)
}

func decodeTypedArray(j any) (*TypedArray, error) {
	// Extract element kind, view offset/length, and the hex-encoded backing buffer.
	m, ok := j.(map[string]any)
	if !ok {
		return nil, invalidSnapshot("malformed typed array.")
	}
	kind, err := asUint64(m["kind"])
	if err != nil || kind > uint64(TypedFloat64) {
		return nil, invalidSnapshot("malformed typed array kind.")
	}
	offset, err := asUint64(m["offset"])
	if err != nil || offset > math.MaxInt32 {
		return nil, invalidSnapshot("malformed typed array offset.")
	}
	length, err := asUint64(m["length"])
	if err != nil || length > math.MaxInt32 {
		return nil, invalidSnapshot("malformed typed array length.")
	}

	// Decode the backing byte buffer and construct the TypedArray view.
	buf, err := decodeHexString(m["buf"])
	if err != nil {
		return nil, invalidSnapshot("malformed typed array buffer.")
	}
	return &TypedArray{
		Kind:   TypedArrayKind(kind),
		Buf:    NewSharedBytes(buf),
		Offset: int(offset),
		Length: int(length),
	}, nil
}

func decodeBound(j any) (*BoundFunc, error) {
	// Extract bound target, receiver, and partially applied arguments.
	m, ok := j.(map[string]any)
	if !ok {
		return nil, invalidSnapshot("malformed bound function.")
	}
	target, err := decodeVal(m["target"])
	if err != nil {
		return nil, invalidSnapshot("malformed bound function target.")
	}
	thisVal, err := decodeVal(m["this"])
	if err != nil {
		return nil, invalidSnapshot("malformed bound function receiver.")
	}

	// Decode bound argument list.
	args, err := decodeVals(m["args"])
	if err != nil {
		return nil, invalidSnapshot("malformed bound function arguments.")
	}
	return &BoundFunc{Target: target, This: thisVal, Args: args}, nil
}

func decodePromise(j any) (*PromiseData, error) {
	// Extract promise state, settled result, pending reactions, and rejection origin.
	m, ok := j.(map[string]any)
	if !ok {
		return nil, invalidSnapshot("malformed promise.")
	}
	state, err := asUint64(m["state"])
	if err != nil || state > uint64(PromiseRejected) {
		return nil, invalidSnapshot("malformed promise state.")
	}
	result, err := decodeVal(m["result"])
	if err != nil {
		return nil, invalidSnapshot("malformed promise result.")
	}
	rawReactions, err := asSlice(m["reactions"])
	if err != nil {
		return nil, invalidSnapshot("malformed promise reactions.")
	}

	// Decode pending promise reactions.
	reactions := make([]Reaction, len(rawReactions))
	for i, item := range rawReactions {
		arr, err := asSlice(item)
		if err != nil || len(arr) != 3 {
			return nil, invalidSnapshot("malformed promise reaction.")
		}
		pid, err := asUint64(arr[0])
		if err != nil || pid > math.MaxUint32 {
			return nil, invalidSnapshot("malformed promise reaction promise.")
		}
		handler, err := decodeVal(arr[1])
		if err != nil {
			return nil, invalidSnapshot("malformed promise reaction handler.")
		}
		kind, err := asUint64(arr[2])
		if err != nil || kind > math.MaxUint8 {
			return nil, invalidSnapshot("malformed promise reaction kind.")
		}
		reactions[i] = Reaction{Promise: ID(pid), Handler: handler, Kind: uint8(kind)}
	}

	// Decode optional rejection trace metadata.
	p := &PromiseData{State: PromiseState(state), Result: result, Reactions: reactions}
	if rawThrown := m["thrown"]; rawThrown != nil {
		tm, ok := rawThrown.(map[string]any)
		if !ok {
			return nil, invalidSnapshot("malformed promise thrown.")
		}
		offset, err := asUint64(tm["offset"])
		if err != nil || offset > math.MaxUint32 {
			return nil, invalidSnapshot("malformed promise thrown offset.")
		}
		trace, ok := tm["trace"].(string)
		if !ok {
			return nil, invalidSnapshot("malformed promise thrown trace.")
		}
		source, err := asUint64(tm["source"])
		if err != nil || source > math.MaxUint32 {
			return nil, invalidSnapshot("malformed promise thrown source.")
		}
		p.Thrown = &Thrown{Offset: uint32(offset), Trace: trace, Source: uint32(source)}
	}
	return p, nil
}

func decodeGenerator(vm *VM, j any) (*GenState, error) {
	// Extract the generator's suspended frame and completion flag.
	m, ok := j.(map[string]any)
	if !ok {
		return nil, invalidSnapshot("malformed generator.")
	}
	frame, err := decodeSavedFrame(vm, m["frame"])
	if err != nil {
		return nil, invalidSnapshot("malformed generator frame.")
	}
	done, ok := m["done"].(bool)
	if !ok {
		return nil, invalidSnapshot("malformed generator done flag.")
	}
	return &GenState{Frame: frame, Done: done}, nil
}

func encodeSettlement(p ID, s *Settlement) any {
	switch s.Kind {
	case SettlementUndefined:
		return []any{float64(p), "u"}
	case SettlementInterrupted:
		return []any{float64(p), "int"}
	case SettlementLost:
		return []any{float64(p), "lost", s.LostMsg}
	case SettlementFailure:
		f := s.Failure
		if f == nil {
			f = &HostFailure{}
		}
		return []any{float64(p), "fail", f.Kind, encodeHostString(f.Message), encodeHostStrings(f.Suggestions)}
	case SettlementHost:
		if s.Host == nil {
			return []any{float64(p), "u"}
		}
		return []any{float64(p), "host", s.Host.Label, s.Host.Owner, s.Host.OK, encodeHostValue(&s.Host.Result)}
	default:
		return []any{float64(p), "u"}
	}
}

func decodeSettlement(j any) (InboxEntry, error) {
	// Parse [promiseId, tag, ...] inbox settlement entry.
	arr, err := asSlice(j)
	if err != nil || len(arr) < 2 {
		return InboxEntry{}, invalidSnapshot("malformed settlement.")
	}
	p, err := asUint64(arr[0])
	if err != nil {
		return InboxEntry{}, err
	}
	tag, _ := arr[1].(string)
	entry := InboxEntry{Promise: ID(p)}
	switch tag {
	case "u":
		entry.Settlement = Settlement{Kind: SettlementUndefined}
	case "int":
		entry.Settlement = Settlement{Kind: SettlementInterrupted}
	case "lost":
		if len(arr) < 3 {
			return InboxEntry{}, invalidSnapshot("malformed lost settlement.")
		}
		msg, _ := arr[2].(string)
		entry.Settlement = Settlement{Kind: SettlementLost, LostMsg: msg}
	case "fail":
		if len(arr) < 5 {
			return InboxEntry{}, invalidSnapshot("malformed failure settlement.")
		}
		kind, _ := arr[2].(string)
		msg, err := decodeHostString(arr[3])
		if err != nil {
			return InboxEntry{}, err
		}
		sugs, err := decodeHostStrings(arr[4])
		if err != nil {
			return InboxEntry{}, err
		}
		entry.Settlement = Settlement{
			Kind:    SettlementFailure,
			Failure: &HostFailure{Kind: kind, Message: msg, Suggestions: sugs},
		}
	case "host":
		if len(arr) < 6 {
			return InboxEntry{}, invalidSnapshot("malformed host settlement.")
		}
		label, _ := arr[2].(string)
		owner, _ := arr[3].(string)
		okFlag, _ := arr[4].(bool)
		res, err := decodeHostValue(arr[5])
		if err != nil {
			return InboxEntry{}, err
		}
		entry.Settlement = Settlement{
			Kind: SettlementHost,
			Host: &Settled{Label: label, Owner: owner, OK: okFlag, Result: res},
		}
	default:
		return InboxEntry{}, invalidSnapshot("unknown settlement kind.")
	}
	return entry, nil
}

func encodeHostState(vm *VM) map[string]any {
	// Serialize suspendable in-flight calls (idempotent and started durable) as restarts.
	var restarts []any
	if vm.Host != nil {
		calls := make([]*InFlight, 0, len(vm.Host.Calls))
		for _, c := range vm.Host.Calls {
			if c != nil {
				calls = append(calls, c)
			}
		}
		sort.Slice(calls, func(i, j int) bool { return calls[i].Call < calls[j].Call })
		for _, c := range calls {
			encArgs := make([]any, len(c.Args))
			for i := range c.Args {
				encArgs[i] = encodeHostValue(&c.Args[i])
			}
			var durable any
			if c.Kind == CallDurable {
				c.DurableMu.Lock()
				if c.DurableData != nil {
					durable = encodeData(c.DurableData)
				}
				c.DurableMu.Unlock()
			}
			restarts = append(restarts, map[string]any{
				"call":    float64(c.Call),
				"label":   c.Label,
				"kind":    float64(c.Kind),
				"promise": float64(c.Promise),
				"key":     c.Key,
				"args":    encArgs,
				"durable": durable,
			})
		}
	}
	if restarts == nil {
		restarts = []any{}
	}
	return map[string]any{
		"restarts": restarts,
	}
}

func decodeHostState(vm *VM, raw any) error {
	// Reconstruct queued host restarts in preserved order.
	m, err := asMap(raw)
	if err != nil {
		return err
	}
	rawRestarts, err := asSlice(m["restarts"])
	if err != nil {
		return err
	}
	if vm.Host == nil {
		vm.Host = BareRunHost()
	}
	vm.Host.Restarts = make([]Restart, 0, len(rawRestarts))
	for _, item := range rawRestarts {
		rm, err := asMap(item)
		if err != nil {
			return err
		}
		callID, err := asUint64(rm["call"])
		if err != nil {
			return err
		}
		kindNum, err := asUint64(rm["kind"])
		if err != nil {
			return err
		}
		promiseID, err := asUint64(rm["promise"])
		if err != nil {
			return err
		}
		label, _ := rm["label"].(string)
		key, _ := rm["key"].(string)
		var args []HostValue
		if rawArgs, err := asSlice(rm["args"]); err == nil {
			args = make([]HostValue, len(rawArgs))
			for i, a := range rawArgs {
				hv, err := decodeHostValue(a)
				if err != nil {
					return err
				}
				args[i] = hv
			}
		}
		var durable *Data
		if rm["durable"] != nil {
			d, err := decodeData(rm["durable"])
			if err != nil {
				return err
			}
			durable = &d
		}
		vm.Host.Restarts = append(vm.Host.Restarts, Restart{
			Call:        callID,
			Label:       label,
			Kind:        CallKind(kindNum),
			Promise:     ID(promiseID),
			Key:         key,
			Args:        args,
			DurableData: durable,
		})
	}
	return nil
}

// jsonEqual compares two decoded JSON values structurally without marshaling.
func jsonEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch av := a.(type) {
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case float64:
		bv, ok := b.(float64)
		return ok && math.Float64bits(av) == math.Float64bits(bv)
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			ov, exists := bv[k]
			if !exists || !jsonEqual(v, ov) {
				return false
			}
		}
		return true
	default:
		return false
	}
}
