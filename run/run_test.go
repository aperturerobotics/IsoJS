package run

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/fnv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCompileProgramAndModuleBytesRoundTrip(t *testing.T) {
	// Compile a valid program and check accessors.
	compiled, diag := CompileProgram("const x = (1 + 2);", true, 3, DefaultMaxSourceBytes, RunStackBudget)
	if diag != nil || compiled == nil {
		t.Fatalf("CompileProgram failed: %+v", diag)
	}
	if compiled.Code() != "const x = (1 + 2);" || !compiled.IsTypeScript() || compiled.LineOffset() != 3 {
		t.Fatalf("unexpected Compiled metadata")
	}

	// Compile a syntax error and verify line offset adjustment and stack frame line.
	_, errDiag := CompileProgram("\n\n\nconst a = );", false, 2, DefaultMaxSourceBytes, RunStackBudget)
	if errDiag == nil || errDiag.Kind != DiagParseError || errDiag.Location == nil {
		t.Fatalf("expected parse error diagnostic with location, got %+v", errDiag)
	}
	if errDiag.Location.Line != 2 {
		t.Fatalf("expected adjusted line 2, got %d", errDiag.Location.Line)
	}
	if !strings.Contains(string(errDiag.Message), "at <program>:2:") {
		t.Fatalf("expected frame line in message, got %q", errDiag.Message)
	}

	// Reject sources exceeding maxSourceBytes.
	_, bigDiag := CompileProgram("123456", false, 0, 3, RunStackBudget)
	if bigDiag == nil || !strings.Contains(string(bigDiag.Message), "larger than 3 bytes") {
		t.Fatalf("expected size limit diagnostic, got %+v", bigDiag)
	}

	// Compile a named module and round-trip through ToBytes / CompiledModuleFromBytes.
	mod, mDiag := CompileModule("export const v = [1, 2];", "helper.ts", true, 1, DefaultMaxSourceBytes)
	if mDiag != nil || mod == nil {
		t.Fatalf("CompileModule failed: %+v", mDiag)
	}
	raw := mod.ToBytes()
	decoded, err := CompiledModuleFromBytes(raw)
	if err != nil {
		t.Fatalf("CompiledModuleFromBytes failed: %v", err)
	}
	if decoded.Name() != "helper.ts" || decoded.Code() != mod.Code() || !decoded.IsTypeScript() || decoded.LineOffset() != 1 {
		t.Fatalf("decoded module metadata mismatch: %+v", decoded)
	}

	// Verify corruption detection: checksum mismatch, bad magic, truncated header.
	corrupted := append([]byte(nil), raw...)
	corrupted[len(corrupted)-1] ^= 0xFF
	if _, err := CompiledModuleFromBytes(corrupted); err == nil {
		t.Fatalf("expected checksum mismatch error")
	}
	badMagic := append([]byte(nil), raw...)
	badMagic[0] = 'X'
	if _, err := CompiledModuleFromBytes(badMagic); err == nil {
		t.Fatalf("expected bad magic error")
	}
	if _, err := CompiledModuleFromBytes(raw[:8]); err == nil {
		t.Fatalf("expected truncated header error")
	}
}

func TestExecutePanicRecoveryAndBindings(t *testing.T) {
	// Verify host globals override bindings of the same name.
	rt := NewRuntime(RuntimeSetup{
		HostGlobals: map[string]Value{
			"hostVal": NumValue(100),
		},
	})
	opts := &ProgramOptions{
		Bindings: []Binding{
			{Name: "hostVal", Value: NumberData(1)},
			{Name: "userVal", Value: NumberData(2)},
		},
	}
	running, failOut := Start(rt, SourceCode("const a = 1;"), opts)
	if failOut != nil {
		t.Fatalf("Start failed: %+v", failOut)
	}
	if v, ok := running.VM.GlobalMap[running.VM.Atoms.Intern("userVal")]; !ok || v.Num != 2 {
		t.Fatalf("expected userVal binding = 2, got %+v", v)
	}
	if v, ok := running.VM.GlobalMap[running.VM.Atoms.Intern("hostVal")]; ok && v.Num == 1 {
		t.Fatalf("host global should not be overwritten by binding")
	}

	// Verify Execute recovers panics as Internal interpreter error.
	panicRT := NewRuntime(RuntimeSetup{
		RunHook: func(r *Running) (Outcome, error) {
			panic("boom")
		},
	})
	out := Execute(panicRT, SourceCode("1 + 1"), nil)
	if out.IsOK() || out.Err == nil || string(out.Err.Message) != "Internal interpreter error." {
		t.Fatalf("expected internal interpreter error, got %+v", out)
	}

	// Verify FailedInterrupted and FailedSuspended helpers.
	if fi := FailedInterrupted(); fi.IsOK() || !strings.Contains(string(fi.Err.Message), "interrupted") {
		t.Fatalf("unexpected FailedInterrupted: %+v", fi)
	}
	if fs := FailedSuspended(); fs.IsOK() || !strings.Contains(string(fs.Err.Message), "run_resumable") {
		t.Fatalf("unexpected FailedSuspended: %+v", fs)
	}
}

func TestStartForResumeAndBootImage(t *testing.T) {
	// Configure a runtime with a boot image and host globals.
	bootAtoms := FreshStrings()
	bootGlobalAtom := bootAtoms.Intern("bootGlobal")
	boot := &BootImage{
		Digest:      "boot-v1",
		GlobalNames: []Atom{bootGlobalAtom},
		Atoms:       bootAtoms,
		Protos: []*FuncProto{
			{Code: []Op{OpReturn}, Name: bootAtoms.Intern("bootEntry")},
		},
	}
	rt := NewRuntime(RuntimeSetup{
		Boot:     boot,
		ScopeIDs: []string{"scope-a"},
		HostGlobals: map[string]Value{
			"bootGlobal": NumValue(7),
		},
	})

	hostsID := HostsIDWith(rt.Setup().HostGlobals, rt.Setup().ScopeIDs, &boot.Digest)
	resumed, err := StartForResume(rt, Restored{
		Code:       "const x = 1;",
		RunID:      "run-42",
		Metadata:   StringData("meta"),
		Steps:      1234,
		Hosts:      hostsID,
		LineOffset: 2,
	})
	if err != nil {
		t.Fatalf("StartForResume failed: %v", err)
	}
	if resumed.Running.VM.Host.Meter.Steps != 1234 || resumed.Running.Entry != 1 || resumed.Bytecode == "" {
		t.Fatalf("unexpected resumed state: steps=%d entry=%d hash=%q", resumed.Running.VM.Host.Meter.Steps, resumed.Running.Entry, resumed.Bytecode)
	}

	// Mismatched hosts digest must be rejected.
	if _, err := StartForResume(rt, Restored{
		Code:  "const x = 1;",
		Hosts: "wrong-digest",
	}); err == nil {
		t.Fatalf("expected SnapshotError for mismatched hosts")
	}
}

func TestRunOutcomeDiagnosticsWarningsAndTruncation(t *testing.T) {
	// Test unhandled promise rejections sorted by promise ID and inbox settlement.
	vm := NewVM(nil, Limits{}, nil)
	p1 := vm.Alloc(&Obj{Kind: KindPromise, Promise: &PromiseData{}})
	p2 := vm.Alloc(&Obj{Kind: KindPromise, Promise: &PromiseData{}})
	vm.Inbox = []InboxItem{
		{Promise: p2, Settlement: Settlement{Kind: SettleRejected, Value: vm.StrVal("second")}},
		{Promise: p1, Settlement: Settlement{Kind: SettleRejected, Value: vm.StrVal("first")}},
	}
	val := NumValue(42)
	vm.OutcomeVal = &val
	vm.Logs = []string{"line1", "line2"}

	out := RunOutcome(vm, "1")
	if !out.IsOK() || out.Result == nil || out.Result.Number != 42 {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	if len(out.Warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %d", len(out.Warnings))
	}
	if !strings.Contains(string(out.Warnings[0].Message), "'first'") || !strings.Contains(string(out.Warnings[1].Message), "'second'") {
		t.Fatalf("warnings not sorted by promise creation order: %+v", out.Warnings)
	}

	// Test firstFrame parsing with module names and JS line terminators.
	mods := []*ModuleSource{{Name: "mod.js"}}
	loc, found := firstFrame("Error: boom\r\n    at foo (mod.js:12:5)\u2028    at <program>:3:4", mods)
	if !found || loc == nil || loc.Line != 12 || loc.Column != 5 {
		t.Fatalf("unexpected firstFrame: loc=%+v found=%v", loc, found)
	}

	// Test boundOutput truncating result, warnings, and logs independently.
	limit := 20
	big := StringData(HostString(strings.Repeat("a", 50)))
	bounded := boundOutput(Outcome{
		Result: &big,
		Warnings: []Diagnostic{
			makeDiagnostic(DiagExecutionFailure, strings.Repeat("w", 30)),
		},
		Logs: []HostString{"hello", "world"},
	}, &limit, 3)
	if !bounded.Truncated {
		t.Fatalf("expected output to be marked truncated")
	}
	if !strings.Contains(string(bounded.Result.Str), "[result truncated:") {
		t.Fatalf("expected truncated result notice, got %q", bounded.Result.Str)
	}
	if len(bounded.Warnings) != 1 || bounded.Warnings[0].Kind != DiagTruncated {
		t.Fatalf("expected omitted warnings notice, got %+v", bounded.Warnings)
	}
	if len(bounded.Logs) != 1 || !strings.Contains(string(bounded.Logs[0]), "[logs truncated: showing 0 of 5 lines]") {
		t.Fatalf("expected truncated logs notice, got %+v", bounded.Logs)
	}
}

func TestExecuteCompiledCallMainFinishAndStructuredErrors(t *testing.T) {
	// Compile directly and execute through CompiledCode + CallMain + Finish.
	atoms := FreshStrings()
	if _, cerr := Compile("const z = 1;", false, atoms, DefaultMaxSourceBytes); cerr != nil {
		t.Fatalf("Compile failed: %v", cerr)
	}
	compiled, diag := CompileProgram("line1\nline2\nline3", false, 0, DefaultMaxSourceBytes, RunStackBudget)
	if diag != nil {
		t.Fatalf("CompileProgram failed: %+v", diag)
	}

	lines := [2]uint32{2, 3}
	rt := NewRuntime(RuntimeSetup{
		ProgramLines: &lines,
		RunHook: func(r *Running) (Outcome, error) {
			r.VM.CallHook = func(vm *VM, callee Value, this Value, args []Value) (Value, error) {
				return NumValue(77), nil
			}
			CallMain(r.VM, r.Entry)
			return Finish(r), nil
		},
	})
	out := Execute(rt, CompiledCode(compiled), nil)
	if !out.IsOK() || out.Result == nil || out.Result.Number != 77 {
		t.Fatalf("Execute(CompiledCode) failed: %+v", out)
	}

	// Test diagnoseStructuredError and diagnoseErrorObj (including pending stack).
	vm := NewVM(nil, Limits{}, nil)
	off := uint32(6)
	hostErrID := vm.Alloc(&Obj{
		Proto: &vm.Realm.ErrorProto,
		Kind:  KindError,
		ErrFailure: &ErrorFailure{
			Kind:    DiagExecutionFailure,
			Message: "host denied",
			Offset:  &off,
			Host:    true,
		},
	})
	vm.Host.Suggestions[hostErrID] = []HostString{"try again"}
	d1 := diagnose(vm, ObjValue(hostErrID), "line1\nline2")
	if !strings.Contains(string(d1.Message), "Error: host denied") || len(d1.Suggestions) != 1 {
		t.Fatalf("unexpected structured error diagnostic: %+v", d1)
	}

	plainErr := vm.TypeError("bad input")
	plainID, _ := plainErr.AsObj()
	vm.Heap[plainID].Props.Prop(vm.Names.Stack).Flags |= PropPendingStack
	d2 := diagnose(vm, plainErr, "x")
	if !strings.Contains(string(d2.Message), "TypeError: bad input") {
		t.Fatalf("unexpected plain error diagnostic: %+v", d2)
	}
}

// psbcBlob wraps payload in a valid header (magic, version, FNV-64a checksum).
func psbcBlob(payload []byte) []byte {
	h := fnv.New64a()
	_, _ = h.Write(payload)
	var out bytes.Buffer
	out.WriteString(psbcMagic)
	_ = binary.Write(&out, binary.LittleEndian, psbcVersion)
	_ = binary.Write(&out, binary.LittleEndian, h.Sum64())
	out.Write(payload)
	return out.Bytes()
}

// payloadBuilder assembles little-endian module payload fields.
type payloadBuilder struct{ bytes.Buffer }

func (p *payloadBuilder) u8(v uint8) *payloadBuilder { p.WriteByte(v); return p }
func (p *payloadBuilder) u16(v uint16) *payloadBuilder {
	_ = binary.Write(p, binary.LittleEndian, v)
	return p
}
func (p *payloadBuilder) u32(v uint32) *payloadBuilder {
	_ = binary.Write(p, binary.LittleEndian, v)
	return p
}
func (p *payloadBuilder) str(s string) *payloadBuilder {
	p.u32(uint32(len(s)))
	p.WriteString(s)
	return p
}
func (p *payloadBuilder) raw(b ...byte) *payloadBuilder { p.Write(b); return p }

// meta writes the name, code, typescript flag, and line offset fields.
func (p *payloadBuilder) meta() *payloadBuilder { return p.str("m").str("c").u8(0).u32(0) }

// proto writes a full proto header followed by ops.
func (p *payloadBuilder) proto(ops ...byte) *payloadBuilder {
	p.u32(7).u16(1).u16(2).u16(3).u32(4).u8(ClassBase).u16(0xFF).u32(uint32(len(ops)))
	return p.raw(ops...)
}

func decodeErr(t *testing.T, data []byte, want string) {
	t.Helper()
	m, err := CompiledModuleFromBytes(data)
	if err == nil {
		t.Fatalf("expected decode error %q, got module %+v", want, m)
	}
	var de *DecodeError
	if !errors.As(err, &de) {
		t.Fatalf("expected *DecodeError, got %T", err)
	}
	if !strings.Contains(de.Error(), want) {
		t.Fatalf("expected error containing %q, got %q", want, de.Error())
	}
}

func TestStringersAndDecodeError(t *testing.T) {
	c, diag := CompileProgram("abc", false, 0, DefaultMaxSourceBytes, RunStackBudget)
	if diag != nil {
		t.Fatalf("CompileProgram failed: %+v", diag)
	}
	if got := c.String(); got != "Compiled{bytes: 3}" {
		t.Fatalf("unexpected Compiled.String: %q", got)
	}
	m, diag := CompileModule("x;", "mod.js", false, 0, DefaultMaxSourceBytes)
	if diag != nil {
		t.Fatalf("CompileModule failed: %+v", diag)
	}
	if got := m.String(); got != `CompiledModule{name: "mod.js", bytes: 2}` {
		t.Fatalf("unexpected CompiledModule.String: %q", got)
	}
	if got := (&DecodeError{Message: "bad blob"}).Error(); got != "bad blob" {
		t.Fatalf("unexpected DecodeError.Error: %q", got)
	}

	// Module compile errors are reported against the module's name.
	_, mdiag := CompileModule("(", "broken.js", false, 0, DefaultMaxSourceBytes)
	if mdiag == nil || !strings.Contains(string(mdiag.Message), "at broken.js:") {
		t.Fatalf("expected module-named diagnostic, got %+v", mdiag)
	}
}

func TestCompiledModuleFromBytesRoundTripAllFlags(t *testing.T) {
	// Every proto flag, counter, and global survives a round trip.
	pr := &FuncProto{
		Code: []Op{OpNop, OpReturn}, Name: 9, NParams: 1, Length: 2, NLocals: 3, SourceTag: 4, Class: ClassDerived,
		IsAsync: true, IsGenerator: true, IsArrow: true, IsProgram: true, IsModuleEntry: true,
		Home: true, NeedsExtra: true, Implicit: true,
	}
	m := &CompiledModule{
		source:  &ModuleSource{Name: "n", Code: "c", TypeScript: false, LineOffset: 5},
		program: &Program{Protos: []*FuncProto{{Code: []Op{OpReturn}}, pr}, Globals: []Atom{11, 12}, Entry: 1},
		atoms:   ModuleStrings{Entries: []string{"a", "bb"}},
	}
	got, err := CompiledModuleFromBytes(m.ToBytes())
	if err != nil {
		t.Fatalf("round trip failed: %v", err)
	}
	gp := got.program.Protos[1]
	if gp.Name != 9 || gp.NParams != 1 || gp.Length != 2 || gp.NLocals != 3 || gp.SourceTag != 4 || gp.Class != ClassDerived ||
		!gp.IsAsync || !gp.IsGenerator || !gp.IsArrow || !gp.IsProgram || !gp.IsModuleEntry || !gp.Home || !gp.NeedsExtra ||
		!gp.Implicit || len(gp.Code) != 2 {
		t.Fatalf("proto mismatch: %+v", gp)
	}
	if got.program.Entry != 1 || len(got.program.Globals) != 2 || got.program.Globals[1] != 12 {
		t.Fatalf("program mismatch: %+v", got.program)
	}
	if len(got.atoms.Entries) != 2 || got.atoms.Entries[1] != "bb" || got.LineOffset() != 5 || got.IsTypeScript() {
		t.Fatalf("metadata mismatch: %+v %+v", got.atoms, got.source)
	}

	// A module whose trailing prototype has zero opcodes must also round-trip cleanly.
	emptyLast := &CompiledModule{
		source:  &ModuleSource{Name: "", Code: "", TypeScript: false, LineOffset: 0},
		program: &Program{Protos: []*FuncProto{{Code: nil}}, Entry: 0},
		atoms:   ModuleStrings{},
	}
	gotEmpty, err := CompiledModuleFromBytes(emptyLast.ToBytes())
	if err != nil {
		t.Fatalf("empty trailing proto round trip failed: %v", err)
	}
	if len(gotEmpty.program.Protos) != 1 || len(gotEmpty.program.Protos[0].Code) != 0 {
		t.Fatalf("unexpected decoded empty proto: %+v", gotEmpty.program.Protos)
	}
}

type decodeCase struct {
	name    string
	payload *payloadBuilder
	want    string
}

func TestCompiledModuleFromBytesMalformed(t *testing.T) {
	valid := (&payloadBuilder{}).meta().u32(0).u32(0).u32(0).u32(1).proto(byte(OpReturn))
	if _, err := CompiledModuleFromBytes(psbcBlob(valid.Bytes())); err != nil {
		t.Fatalf("baseline payload should decode: %v", err)
	}

	// Header checks.
	decodeErr(t, []byte("PSBC"), "truncated module header")
	bad := psbcBlob(valid.Bytes())
	copy(bad, "XXXX")
	decodeErr(t, bad, "invalid module magic")
	bad = psbcBlob(valid.Bytes())
	binary.LittleEndian.PutUint32(bad[4:8], 2)
	decodeErr(t, bad, "unsupported module version 2")
	bad = psbcBlob(valid.Bytes())
	bad[len(bad)-1] ^= 0xFF
	decodeErr(t, bad, "module checksum mismatch")
	decodeErr(t, psbcBlob(append(append([]byte(nil), valid.Bytes()...), 0)), "trailing bytes in module payload")

	cases := []decodeCase{
		// Source metadata.
		{"name length", (&payloadBuilder{}).raw(1, 0), "truncated string length"},
		{"name too long", (&payloadBuilder{}).u32(100).raw('a'), "string length exceeds remaining payload"},
		{"empty name missing code", (&payloadBuilder{}).u32(0), "truncated string length"},
		{"code missing", (&payloadBuilder{}).str("m"), "truncated string length"},
		{"bool missing", (&payloadBuilder{}).str("m").str("c"), "truncated bool"},
		{"bool invalid", (&payloadBuilder{}).str("m").str("c").u8(2), "invalid bool byte"},
		{"line offset", (&payloadBuilder{}).str("m").str("c").u8(1).raw(0, 0), "truncated line offset"},

		// String table.
		{"table count", (&payloadBuilder{}).meta().raw(0), "truncated string table count"},
		{"table count over cap", (&payloadBuilder{}).meta().u32(maxDecodedStrings + 1), "string table count exceeds limit"},
		{"table count over payload", (&payloadBuilder{}).meta().u32(3).u32(0).u32(0), "string table count exceeds limit"},
		{"table entry truncated", (&payloadBuilder{}).meta().u32(2).str("abcd"), "truncated string length"},

		// Program header and globals.
		{"entry", (&payloadBuilder{}).meta().u32(0).raw(0), "truncated entry index"},
		{"global count", (&payloadBuilder{}).meta().u32(0).u32(0).raw(0), "truncated global count"},
		{"global count over cap", (&payloadBuilder{}).meta().u32(0).u32(0).u32(maxDecodedStrings + 1), "global count exceeds limit"},
		{"global count over payload", (&payloadBuilder{}).meta().u32(0).u32(0).u32(2).u32(1), "global count exceeds limit"},
		{"proto count", (&payloadBuilder{}).meta().u32(0).u32(0).u32(1).u32(5), "truncated proto count"},
		{"proto count over cap", (&payloadBuilder{}).meta().u32(0).u32(0).u32(0).u32(maxDecodedProtos + 1), "proto count exceeds limit"},
		{"proto count over payload", (&payloadBuilder{}).meta().u32(0).u32(0).u32(0).u32(2).proto(byte(OpReturn)), "proto count exceeds limit"},
		{"entry out of range", (&payloadBuilder{}).meta().u32(0).u32(1).u32(0).u32(1).proto(byte(OpReturn)), "entry index out of range"},
		{"opcodes over payload", (&payloadBuilder{}).meta().u32(0).u32(0).u32(0).u32(1).
			u32(7).u16(1).u16(2).u16(3).u32(4).u8(0).u16(0).u32(5).raw(1), "proto opcode count exceeds bounds"},
		{"opcodes over cap", (&payloadBuilder{}).meta().u32(0).u32(0).u32(0).u32(1).
			u32(7).u16(1).u16(2).u16(3).u32(4).u8(0).u16(0).u32(maxDecodedOps + 1), "proto opcode count exceeds bounds"},
	}

	// Truncate a second proto at each of its header fields: the first proto's opcodes consume the rest.
	fields := []struct {
		keep int
		want string
	}{
		{0, "truncated proto name"},
		{4, "truncated proto nparams"},
		{6, "truncated proto length"},
		{8, "truncated proto nlocals"},
		{10, "truncated proto sourceTag"},
		{14, "truncated proto class"},
		{15, "truncated proto flags"},
		{17, "truncated proto opCount"},
	}
	for _, f := range fields {
		ops := make([]byte, protoHeaderBytes-f.keep)
		second := make([]byte, f.keep)
		cases = append(cases, decodeCase{f.want, (&payloadBuilder{}).meta().u32(0).u32(0).u32(0).u32(2).proto(ops...).raw(second...), f.want})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decodeErr(t, psbcBlob(tc.payload.Bytes()), tc.want)
		})
	}
}

func TestCompileWithBudgetLimits(t *testing.T) {
	// Oversized source is rejected before scanning.
	if _, cerr := compileWithBudget("abcd", false, FreshStrings(), 3, RunStackBudget, false, nil); cerr == nil ||
		cerr.Kind != DiagParseError || !strings.Contains(cerr.Message, "larger than 3 bytes") {
		t.Fatalf("expected size error, got %+v", cerr)
	}

	// Nesting past MaxCompileLevels by compiler.NestingBound is rejected. The
	// bound counts each parenthesis as a token and a group, so psychoscript
	// 0.9.0 refuses 32769 nested parentheses and compiles 32767.
	deep := strings.Repeat("(", 32769) + "1" + strings.Repeat(")", 32769)
	if _, cerr := compileWithBudget(deep, false, FreshStrings(), len(deep), RunStackBudget, false, nil); cerr == nil ||
		!strings.Contains(cerr.Message, "nested too deeply") {
		t.Fatalf("expected nesting error, got %+v", cerr)
	}
	ok := strings.Repeat("(", 32767) + "1" + strings.Repeat(")", 32767)
	if _, cerr := compileWithBudget(ok, false, FreshStrings(), len(ok), RunStackBudget, false, nil); cerr != nil {
		t.Fatalf("expected boundary nesting to compile, got %+v", cerr)
	}

	// Nested budgets reserve headroom; budgets below the headroom leave no inline budget at all.
	var hookCalls int
	hook := func(code string, ts bool, atoms *Strings, sync bool) (*Program, *CompileError) {
		hookCalls++
		if !sync || !ts {
			t.Fatalf("hook should receive typescript and syncModule flags")
		}
		return &Program{Protos: []*FuncProto{{Code: []Op{OpReturn}}}}, nil
	}
	for _, budget := range []int{RunStackBudget - 1, compileNestedBase / 2, 0} {
		if _, cerr := compileWithBudget("(())", true, FreshStrings(), 100, budget, true, hook); cerr != nil {
			t.Fatalf("budget %d: unexpected error %+v", budget, cerr)
		}
		if _, cerr := compileWithBudget(deep, true, FreshStrings(), len(deep), budget, true, hook); cerr == nil {
			t.Fatalf("budget %d: expected nesting error", budget)
		}
	}
	if hookCalls != 3 {
		t.Fatalf("expected hook to run 3 times, ran %d", hookCalls)
	}

	// Compile failures surface from Start as failed outcomes.
	out := Execute(NewRuntime(RuntimeSetup{}), SourceCode("const a = );"), nil)
	if out.IsOK() || out.Err.Kind != DiagParseError || out.Err.Location == nil {
		t.Fatalf("expected parse error outcome, got %+v", out)
	}
}

func TestExecuteRunErrorAndStartVariants(t *testing.T) {
	// A run hook error becomes an execution failure.
	rt := NewRuntime(RuntimeSetup{RunHook: func(r *Running) (Outcome, error) { return Outcome{}, ErrInterrupted }})
	out := Execute(rt, SourceCode("1"), nil)
	if out.IsOK() || out.Err.Kind != DiagExecutionFailure || string(out.Err.Message) != ErrInterrupted.Error() {
		t.Fatalf("expected interrupted failure, got %+v", out)
	}

	// Execute without a hook runs the trivial entry to an undefined (null) result.
	out = Execute(NewRuntime(RuntimeSetup{}), SourceCode("1"), &ProgramOptions{RunID: "r1"})
	if !out.IsOK() || out.Result == nil || out.Result.Kind != DataNull {
		t.Fatalf("expected null result, got %+v", out)
	}

	// Boot errors fail Start with the boot diagnostic.
	bootErr := makeDiagnostic(DiagExecutionFailure, "boot exploded")
	running, fail := Start(NewRuntime(RuntimeSetup{BootErr: &bootErr}), SourceCode("1"), nil)
	if running != nil || fail == nil || string(fail.Err.Message) != "boot exploded" {
		t.Fatalf("expected boot failure, got running=%v fail=%+v", running, fail)
	}

	// A boot image run with bindings: host globals win, boot names and program globals are defined once.
	bootAtoms := FreshStrings()
	shared := bootAtoms.Intern("shared")
	boot := &BootImage{
		Digest:      "d",
		Atoms:       bootAtoms,
		GlobalNames: []Atom{shared, shared},
		Globals:     []Value{NumValue(3)},
		Protos:      []*FuncProto{{Code: []Op{OpReturn}}},
	}
	compiler := func(code string, ts bool, atoms *Strings, sync bool) (*Program, *CompileError) {
		return &Program{
			Protos:  []*FuncProto{{Code: []Op{OpReturn}, Name: atoms.Intern("main")}},
			Globals: []Atom{atoms.Intern("shared"), atoms.Intern("hostOnly"), atoms.Intern("hostOnly")},
		}, nil
	}
	lines := [2]uint32{1, ^uint32(0)}
	rt = NewRuntime(RuntimeSetup{
		Boot:         boot,
		Compiler:     compiler,
		ProgramLines: &lines,
		Locale:       "de-DE",
		HostGlobals:  map[string]Value{"shared": NumValue(1), "hostOnly": NumValue(2)},
	})
	running, fail = Start(rt, SourceCode("a\nb"), &ProgramOptions{
		TypeScript: true,
		Bindings:   []Binding{{Name: "hostOnly", Value: NumberData(99)}, {Name: "extra", Value: StringData("x")}},
	})
	if fail != nil {
		t.Fatalf("boot Start failed: %+v", fail)
	}
	vm := running.VM
	if running.Entry != 1 || !running.TypeScript || vm.Locale != "de-DE" {
		t.Fatalf("unexpected boot running: entry=%d ts=%v locale=%q", running.Entry, running.TypeScript, vm.Locale)
	}
	if v := vm.GlobalMap[vm.Atoms.Intern("hostOnly")]; v.Num != 2 {
		t.Fatalf("host global should win over binding, got %+v", v)
	}
	if v := vm.GlobalMap[vm.Atoms.Intern("shared")]; v.Num != 1 {
		t.Fatalf("host global should win over boot global, got %+v", v)
	}
	if v := vm.GlobalMap[vm.Atoms.Intern("extra")]; v.Kind != ValStr || vm.Text(v.Str) != "x" {
		t.Fatalf("expected extra binding, got %+v", v)
	}
	if vm.ProgramRange == nil || *vm.ProgramRange != [2]uint32{0, 3} {
		t.Fatalf("unexpected program range %v", vm.ProgramRange)
	}
	if vm.Protos[1].Name != vm.Atoms.Intern("main") {
		t.Fatalf("program proto name should be re-interned into the boot table")
	}

	// A boot image without its own atom table starts from a fresh one.
	rt = NewRuntime(RuntimeSetup{Boot: &BootImage{Digest: "e"}})
	if running, fail = Start(rt, SourceCode("1"), nil); fail != nil || running.Entry != 0 {
		t.Fatalf("expected fresh-atoms boot start, got running=%+v fail=%+v", running, fail)
	}
}

func TestStartForResumeVariants(t *testing.T) {
	rt := NewRuntime(RuntimeSetup{})
	hosts := HostsIDWith(rt.Setup().HostGlobals, rt.Setup().ScopeIDs, nil)

	// Source that no longer compiles cannot resume.
	if _, err := StartForResume(rt, Restored{Code: "const a = );", Hosts: hosts}); err == nil ||
		!strings.Contains(err.Error(), "does not compile") {
		t.Fatalf("expected compile failure, got %v", err)
	}

	// Boot failures are reported as snapshot errors.
	bootErr := makeDiagnostic(DiagExecutionFailure, "bad boot")
	if _, err := StartForResume(NewRuntime(RuntimeSetup{BootErr: &bootErr}), Restored{Code: "1"}); err == nil ||
		err.Error() != "Boot module failed: bad boot" {
		t.Fatalf("expected boot failure, got %v", err)
	}

	// A non-boot resume restores steps, line offset, and run identity.
	resumed, err := StartForResume(rt, Restored{
		Code:       "x\ny",
		TypeScript: true,
		LineOffset: 4,
		RunID:      "run-7",
		Metadata:   StringData("m"),
		Hosts:      hosts,
		Steps:      55,
	})
	if err != nil {
		t.Fatalf("StartForResume failed: %v", err)
	}
	vm := resumed.Running.VM
	if vm.Host.Meter.Steps != 55 || vm.LineOffset != 4 || vm.Code != "x\ny" || !resumed.Running.TypeScript {
		t.Fatalf("unexpected resumed VM: steps=%d off=%d code=%q", vm.Host.Meter.Steps, vm.LineOffset, vm.Code)
	}
	if vm.Host.Run.ID != "run-7" || resumed.Bytecode == "" {
		t.Fatalf("unexpected resumed run: %+v %q", vm.Host.Run, resumed.Bytecode)
	}
}

func TestCallMainErrors(t *testing.T) {
	// A thrown VM value becomes the outcome error.
	vm := NewVM(nil, Limits{}, nil)
	thrown := vm.TypeError("thrown")
	vm.CallHook = func(*VM, Value, Value, []Value) (Value, error) { return UndefValue(), ThrowValue(thrown) }
	CallMain(vm, 5)
	if vm.OutcomeErr == nil || !SameValue(*vm.OutcomeErr, thrown) {
		t.Fatalf("expected thrown outcome, got %+v", vm.OutcomeErr)
	}

	// A plain Go error is wrapped as a TypeError carrying its message.
	vm = NewVM(nil, Limits{}, nil)
	vm.CallHook = func(*VM, Value, Value, []Value) (Value, error) { return UndefValue(), errors.New("go failure") }
	CallMain(vm, -1)
	if vm.OutcomeErr == nil {
		t.Fatalf("expected wrapped error")
	}
	if id, _ := vm.OutcomeErr.AsObj(); vm.ErrorToString(id) != "TypeError: go failure" {
		t.Fatalf("unexpected wrapped error: %s", vm.ErrorToString(id))
	}
}

func TestRunOutcomeBranches(t *testing.T) {
	// A fatal error wins over any value; warnings are not collected.
	vm := NewVM(nil, Limits{}, nil)
	v := NumValue(1)
	vm.OutcomeVal = &v
	vm.Fatal = &FatalError{Kind: DiagTimeout, Message: "too slow"}
	out := RunOutcome(vm, "")
	if out.Err == nil || out.Err.Kind != DiagTimeout || string(out.Err.Message) != "too slow" || out.Result != nil {
		t.Fatalf("expected fatal outcome, got %+v", out)
	}

	// Pre-converted result data wins over conversion.
	vm = NewVM(nil, Limits{}, nil)
	vm.OutcomeVal = &v
	rd := StringData("ready")
	vm.ResultData = &rd
	out = RunOutcome(vm, "")
	if !out.IsOK() || out.Result.Str != "ready" {
		t.Fatalf("expected ResultData outcome, got %+v", out)
	}

	// A value that cannot convert to data fails with the conversion error.
	vm = NewVM(nil, Limits{}, nil)
	fn := ObjValue(newPlainClosure(vm, "f"))
	vm.OutcomeVal = &fn
	out = RunOutcome(vm, "")
	if out.IsOK() {
		t.Fatalf("expected conversion failure, got %+v", out)
	}

	// An uncaught throw is diagnosed.
	vm = NewVM(nil, Limits{}, nil)
	thrown := vm.StrVal("oops")
	vm.OutcomeErr = &thrown
	out = RunOutcome(vm, "")
	if out.IsOK() || !strings.Contains(string(out.Err.Message), "oops") {
		t.Fatalf("expected uncaught outcome, got %+v", out)
	}

	// No outcome at all means the program did not finish.
	vm = NewVM(nil, Limits{}, nil)
	out = RunOutcome(vm, "")
	if out.IsOK() || string(out.Err.Message) != "The program did not finish." {
		t.Fatalf("expected unfinished outcome, got %+v", out)
	}
}

func TestDiagnosticJSON(t *testing.T) {
	plain := diagnosticJSON(makeDiagnostic(DiagExecutionFailure, "m"))
	if !strings.Contains(plain, `"message":"m"`) || strings.Contains(plain, "location") {
		t.Fatalf("unexpected plain JSON %s", plain)
	}
	full := diagnosticJSON(Diagnostic{
		Kind:        DiagTruncated,
		Message:     "x",
		Location:    &Location{Line: 3, Column: 4},
		Suggestions: []HostString{"s1", "s2"},
	})
	if !strings.Contains(full, `"line":3`) || !strings.Contains(full, `"column":4`) || !strings.Contains(full, `"s2"`) {
		t.Fatalf("unexpected full JSON %s", full)
	}
}

func TestFirstFrameParsing(t *testing.T) {
	// Recognized line terminators when scanning stacks.
	for _, sep := range []string{"\n", "\r", " ", " ", "\r\n"} {
		loc, found := firstFrame("Error: x"+sep+"    at <program>:4:5", nil)
		if !found || loc == nil || loc.Line != 4 || loc.Column != 5 {
			t.Fatalf("separator %q: loc=%+v found=%v", sep, loc, found)
		}
	}

	// Zero coordinates match the frame but report no location.
	if loc, found := firstFrame("    at <program>:0:0", nil); !found || loc != nil {
		t.Fatalf("zero coordinates: loc=%+v found=%v", loc, found)
	}

	// Module frames resolve through the module sources.
	mods := []*ModuleSource{nil, {Name: "util.js"}}
	if loc, found := firstFrame("    at f (util.js:7:9)", mods); !found || loc == nil || loc.Line != 7 || loc.Column != 9 {
		t.Fatalf("module frame: loc=%+v found=%v", loc, found)
	}

	// Frames that do not parse are skipped.
	for _, text := range []string{
		"    at <program>",
		"    at <program>:1",
		"    at <program>:1:",
		"    at <program>:a:1",
		"    at <program>:1:b",
		"    at mod.js:1:1",
		"no frames",
		"",
	} {
		if loc, found := firstFrame(text, mods); found {
			t.Fatalf("%q: expected no frame, got %+v", text, loc)
		}
	}
}

func TestBoundOutputEdges(t *testing.T) {
	// No limit leaves the outcome untouched.
	big := StringData(HostString(strings.Repeat("a", 100)))
	if out := boundOutput(Outcome{Result: &big}, nil, 5); out.Truncated {
		t.Fatalf("nil limit should not truncate")
	}

	// Zero and negative limits truncate everything without panicking.
	for _, l := range []int{0, -5} {
		lim := l
		out := boundOutput(Outcome{
			Result:   &big,
			Warnings: []Diagnostic{makeDiagnostic(DiagExecutionFailure, "w")},
			Logs:     []HostString{"log"},
		}, &lim, 0)
		if !out.Truncated {
			t.Fatalf("limit %d: expected truncation, got %+v", l, out)
		}
	}

	// Truncation backs off to a rune boundary.
	for lim := 1; lim < 8; lim++ {
		limit := lim
		accents := StringData("ééé")
		out := boundOutput(Outcome{Result: &accents}, &limit, 0)
		if !out.Truncated || !utf8.ValidString(string(out.Result.Str)) {
			t.Fatalf("limit %d: invalid truncation %q", lim, out.Result.Str)
		}
	}

	// Warnings and logs over the limit are summarized.
	w := makeDiagnostic(DiagExecutionFailure, "w")
	limit := len(diagnosticJSON(w))*2 + 3
	out := boundOutput(Outcome{Warnings: []Diagnostic{w, w, w, w}}, &limit, 0)
	if !out.Truncated || len(out.Warnings) >= 4 {
		t.Fatalf("unexpected warning truncation %+v", out.Warnings)
	}
	small := NumberData(1)
	limit = 7
	out = boundOutput(Outcome{Result: &small, Logs: []HostString{"ab", "cd", "ef"}}, &limit, 4)
	if !out.Truncated {
		t.Fatalf("unexpected log truncation %+v", out.Logs)
	}

	// Everything fitting, with dropped lines, still reports the drop.
	limit = 100
	out = boundOutput(Outcome{Result: &small, Logs: []HostString{"ok"}}, &limit, 1)
	if !out.Truncated {
		t.Fatalf("dropped lines should mark truncation: %+v", out)
	}
	out = boundOutput(Outcome{Result: &small, Logs: []HostString{"ok"}}, &limit, 0)
	if out.Truncated {
		t.Fatalf("fitting output should not be truncated: %+v", out)
	}
}

// TestDiagnoseBranches exercises non-Error throws, runtime-reference values,
// and module source resolution.
func TestDiagnoseBranches(t *testing.T) {
	vm := NewVM(NewRunHost(nil, nil, false, NewRun("1", NullData())), Limits{}, nil)
	vm.ModuleSources = []*ModuleSource{{Name: "mod.js", Code: "const x = 1;\nthrow 2;", LineOffset: 0}}

	// Non-Error throw matching ThrownVal with explicit offset and module source.
	thrownNum := NumValue(7)
	off := uint32(13)
	vm.ThrownVal = &thrownNum
	vm.ThrownInfo = &Thrown{Source: 1, Offset: &off}
	d := diagnose(vm, thrownNum, "code")
	if d.Kind != DiagExecutionFailure || d.Location == nil || d.Location.Line != 2 || !strings.Contains(string(d.Message), "mod.js:2:1") {
		t.Fatalf("unexpected non-Error thrown diag: %+v", d)
	}

	// Non-Error throw with explicit trace and runtime-reference value.
	trace := "\n    at custom:1:1"
	fnVal := ObjValue(vm.Alloc(NewObj(&vm.Realm.PromiseProto, KindPromise)))
	vm.ThrownVal = &fnVal
	vm.ThrownInfo = &Thrown{Trace: &trace}
	d = diagnose(vm, fnVal, "code")
	if !strings.Contains(string(d.Message), "Uncaught a non-data value\n    at custom:1:1") {
		t.Fatalf("unexpected runtime-ref diag: %+v", d)
	}
}

// TestDiagnoseStructuredAndErrorObj covers structured ErrorFailure kinds and Error object stack paths.
func TestDiagnoseStructuredAndErrorObj(t *testing.T) {
	vm := NewVM(NewRunHost(nil, nil, false, NewRun("1", NullData())), Limits{}, nil)

	// Host ErrorFailure with empty message and explicit trace.
	trace := "\n    at host:3:4"
	errEmptyHost := vm.Alloc(NewObj(&vm.Realm.ErrorProto, KindError))
	vm.Heap[errEmptyHost].ErrFailure = &ErrorFailure{Kind: DiagExecutionFailure, Host: true, Message: "", Trace: &trace}
	d := diagnose(vm, ObjValue(errEmptyHost), "code")
	if string(d.Message) != "Error\n    at host:3:4" {
		t.Fatalf("unexpected empty host failure diag: %+v", d)
	}

	// Non-host structured ErrorFailure for ExecutionFailure vs default kind (Timeout).
	errExec := vm.Alloc(NewObj(&vm.Realm.TypeErrorProto, KindError))
	vm.DefineFlags(errExec, vm.Names.Name, vm.StrVal("TypeError"), PropHidden)
	vm.Heap[errExec].ErrFailure = &ErrorFailure{Kind: DiagExecutionFailure, Message: "bad type"}
	d = diagnose(vm, ObjValue(errExec), "code")
	if !strings.Contains(string(d.Message), "TypeError: bad type") {
		t.Fatalf("unexpected non-host exec failure diag: %+v", d)
	}

	errTimeout := vm.Alloc(NewObj(&vm.Realm.ErrorProto, KindError))
	vm.Heap[errTimeout].ErrFailure = &ErrorFailure{Kind: DiagTimeout, Message: "timed out"}
	d = diagnose(vm, ObjValue(errTimeout), "code")
	if d.Kind != DiagTimeout || string(d.Message) != "timed out" {
		t.Fatalf("unexpected timeout failure diag: %+v", d)
	}

	// Error object with non-pending stack containing a matching <program> frame.
	errWithStack := vm.Alloc(NewObj(&vm.Realm.ErrorProto, KindError))
	vm.DefineFlags(errWithStack, vm.Names.Stack, vm.StrVal("Error: boom\n    at <program>:2:3"), PropHidden)
	d = diagnose(vm, ObjValue(errWithStack), "a\nb")
	if d.Location == nil || d.Location.Line != 2 || d.Location.Column != 3 {
		t.Fatalf("expected parsed stack location, got %+v", d)
	}

	// Error object without matching frame uses Thrown offset.
	errNoFrame := vm.Alloc(NewObj(&vm.Realm.ErrorProto, KindError))
	vm.DefineFlags(errNoFrame, vm.Names.Message, vm.StrVal("plain"), PropHidden)
	vm.DefineFlags(errNoFrame, vm.Names.Stack, vm.StrVal(""), PropHidden)

	errVal := ObjValue(errNoFrame)
	off := uint32(2)
	vm.ThrownVal = &errVal
	vm.ThrownInfo = &Thrown{Offset: &off}
	d = diagnose(vm, errVal, "a\nb")
	if d.Location == nil || d.Location.Line != 2 || !strings.Contains(string(d.Message), "<program>:2:1") {
		t.Fatalf("expected thrown offset location, got %+v", d)
	}
}

// TestRunOutcomeUnhandledPromiseThrown verifies unhandled promise rejection throw info.
func TestRunOutcomeUnhandledPromiseThrown(t *testing.T) {
	// Unhandled rejection with recorded Promise.Thrown metadata surfaces its location.
	vm := NewVM(NewRunHost(nil, nil, false, NewRun("1", NullData())), Limits{}, nil)
	off := uint32(2)
	prom := vm.Alloc(&Obj{
		Kind: KindPromise,
		Promise: &PromiseData{
			State:  PromiseRejected,
			Thrown: &Thrown{Offset: &off},
		},
	})
	vm.Host.Unhandled = []Unhandled{{Promise: prom, Reason: vm.StrVal("nope")}}
	warns := collectWarnings(vm, "a\nb")
	if len(warns) != 1 || warns[0].Location == nil || warns[0].Location.Line != 2 {
		t.Fatalf("expected warning with location from Promise.Thrown, got %+v", warns)
	}
}
