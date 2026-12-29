package engine_test

import (
	"context"
	"errors"
	"io"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// esmBenchGraph holds a synthetic GoScript-shaped multi-module ES module graph
// with both raw bytes (for fs.ReadFile-style resolvers) and prebuilt strings.
type esmBenchGraph struct {
	// raw maps canonical module paths to raw UTF-8 source bytes.
	raw map[string][]byte
	// files maps canonical module paths to pre-allocated source strings.
	files map[string]string
	// uniqueModules is the number of distinct modules in the graph.
	uniqueModules int
	// expectedTotal is the deterministic checksum exported by /dist/main.js.
	expectedTotal float64
}

// buildESMBenchGraph constructs a deterministic multi-module GoScript-shaped
// ES module graph with a large shared runtime module, shared stdlib modules,
// peer package modules, and barrel re-exports.
func buildESMBenchGraph(modCount int) *esmBenchGraph {
	// Allocate backing maps for the runtime, stdlib, peer modules, and entrypoint.
	const stdCount = 8
	g := &esmBenchGraph{
		raw:   make(map[string][]byte, modCount+stdCount+2),
		files: make(map[string]string, modCount+stdCount+2),
	}
	add := func(id, src string) {
		g.files[id] = src
		g.raw[id] = []byte(src)
		g.uniqueModules++
	}

	// Build a realistic ~160 KB shared GoScript runtime module imported by all modules.
	var rt strings.Builder
	rt.Grow(180 * 1024)
	rt.WriteString("export let bootSeq = 0;\n")
	rt.WriteString("export function nextSeq() { bootSeq += 1; return bootSeq; }\n")
	rt.WriteString("export function makeSlice(n, seed) { const a = new Array(n); for (let i = 0; i < n; i++) a[i] = seed + i; return a; }\n")
	rt.WriteString("export function wrapErr(code, msg) { return { code, msg: `${code}:${msg}` }; }\n")
	rt.WriteString("export class Registry { constructor(name) { this.name = name; this.items = new Map(); } add(k, v) { this.items.set(k, v); return this.items.size; } get(k) { return this.items.get(k); } }\n")
	for i := range 220 {
		id := strconv.Itoa(i)
		rt.WriteString("export function rtHelper_")
		rt.WriteString(id)
		rt.WriteString("(a, b, tag) {\n")
		rt.WriteString("  const table = [a, b, a + b, a * 2 + 1, b * 3 + 2, ")
		rt.WriteString(id)
		rt.WriteString("];\n")
		rt.WriteString("  const meta = { idx: ")
		rt.WriteString(id)
		rt.WriteString(", label: `rt_")
		rt.WriteString(id)
		rt.WriteString("_${tag || \"x\"}`, sum: table[0] + table[1] + table[2] + table[3] + table[4] + table[5] };\n")
		rt.WriteString("  let acc = meta.sum;\n")
		rt.WriteString("  for (let j = 0; j < table.length; j++) { acc += (table[j] ^ j) & 15; }\n")
		rt.WriteString("  return { acc, label: meta.label, id: ")
		rt.WriteString(id)
		rt.WriteString(", extra: `payload_0123456789_abcdefghijklmnopqrstuvwxyz_")
		rt.WriteString(id)
		rt.WriteString("_${acc}` };\n")
		rt.WriteString("}\n")
	}
	rt.WriteString("export const RUNTIME_TAG = \"goscript-runtime-v1\";\n")
	add("/dist/builtin.js", rt.String())

	// Build shared stdlib helper modules imported across many package modules.
	for s := range stdCount {
		sid := strconv.Itoa(s)
		var sb strings.Builder
		sb.Grow(14 * 1024)
		sb.WriteString("import { makeSlice, wrapErr, Registry, nextSeq } from '../builtin.js';\n")
		sb.WriteString("export const STD_ID = ")
		sb.WriteString(sid)
		sb.WriteString(";\n")
		sb.WriteString("export const stdReg = new Registry('std_")
		sb.WriteString(sid)
		sb.WriteString("');\n")
		sb.WriteString("export function stdFold(x, y) { const sl = makeSlice(4, x + STD_ID); return sl[0] + sl[1] + sl[2] + sl[3] + y; }\n")
		sb.WriteString("export function stdErr(m) { return wrapErr(STD_ID, m); }\n")
		sb.WriteString("export class StdCodec { constructor(bias) { this.bias = bias + STD_ID; } encode(v) { return (v + this.bias) * 2; } }\n")
		for k := range 24 {
			ks := strconv.Itoa(k)
			sb.WriteString("export function stdOp_")
			sb.WriteString(ks)
			sb.WriteString("(v) { const rec = { s: ")
			sb.WriteString(sid)
			sb.WriteString(", k: ")
			sb.WriteString(ks)
			sb.WriteString(", msg: `std_")
			sb.WriteString(sid)
			sb.WriteString("_")
			sb.WriteString(ks)
			sb.WriteString("_${v}` }; return rec.s + rec.k + v + rec.msg.length; }\n")
		}
		sb.WriteString("export const stdInit = nextSeq();\n")
		add("/dist/pkg/std_"+sid+".js", sb.String())
	}

	// Build package modules forming a realistic GoScript dependency DAG with barrels.
	expected := 0.0
	for i := range modCount {
		id := strconv.Itoa(i)
		s0 := strconv.Itoa(i % stdCount)
		s1 := strconv.Itoa((i + 3) % stdCount)
		s2 := strconv.Itoa((i + 5) % stdCount)
		var sb strings.Builder
		sb.Grow(3 * 1024)
		sb.WriteString("import * as $ from '../builtin.js';\n")
		sb.WriteString("import { makeSlice, Registry } from '../builtin.js';\n")
		sb.WriteString("import { stdFold as fold0, StdCodec } from './std_")
		sb.WriteString(s0)
		sb.WriteString(".js';\n")
		sb.WriteString("import { stdFold as fold1, stdErr } from './std_")
		sb.WriteString(s1)
		sb.WriteString(".js';\n")
		sb.WriteString("import { STD_ID as stdId2 } from './std_")
		sb.WriteString(s2)
		sb.WriteString(".js';\n")
		if i > 0 {
			p1 := strconv.Itoa(i - 1)
			sb.WriteString("import { MOD_WEIGHT as prevW1 } from './mod_")
			sb.WriteString(p1)
			sb.WriteString(".js';\n")
		}
		if i > 7 {
			p2 := strconv.Itoa(i - 7)
			sb.WriteString("import { modScore as prevScore2 } from './mod_")
			sb.WriteString(p2)
			sb.WriteString(".js';\n")
		}
		if i%20 == 19 && i >= 2 {
			b1 := strconv.Itoa(i - 2)
			sb.WriteString("export { MOD_WEIGHT as reWeight, modScore as reScore } from './mod_")
			sb.WriteString(b1)
			sb.WriteString(".js';\n")
			sb.WriteString("export * from './std_")
			sb.WriteString(s0)
			sb.WriteString(".js';\n")
		}
		sb.WriteString("export const MOD_ID = ")
		sb.WriteString(id)
		sb.WriteString(";\n")
		sb.WriteString("export const MOD_WEIGHT = ")
		sb.WriteString(strconv.Itoa((i % 11) + 1))
		sb.WriteString(";\n")
		sb.WriteString("export let modCalls = 0;\n")
		sb.WriteString("const localReg = new Registry('mod_")
		sb.WriteString(id)
		sb.WriteString("');\n")
		sb.WriteString("const codec = new StdCodec(")
		sb.WriteString(strconv.Itoa(i % 7))
		sb.WriteString(");\n")
		sb.WriteString("export class Service_")
		sb.WriteString(id)
		sb.WriteString(" {\n")
		sb.WriteString("  constructor(seed) { this.seed = seed; this.tag = `svc_")
		sb.WriteString(id)
		sb.WriteString("_${seed}`; }\n")
		sb.WriteString("  run(v) {\n")
		sb.WriteString("    const sl = makeSlice(3, v + this.seed);\n")
		sb.WriteString("    const err = stdErr(this.tag);\n")
		sb.WriteString("    return sl[0] + sl[1] + sl[2] + codec.encode(v) + err.code;\n")
		sb.WriteString("  }\n")
		sb.WriteString("}\n")
		sb.WriteString("export function modScore(x) {\n")
		sb.WriteString("  modCalls += 1;\n")
		sb.WriteString("  const base = fold0(x, MOD_WEIGHT) + fold1(x, stdId2);\n")
		sb.WriteString("  return base + $.RUNTIME_TAG.length;\n")
		sb.WriteString("}\n")
		sb.WriteString("export function initMod() {\n")
		sb.WriteString("  localReg.add('w', MOD_WEIGHT);\n")
		sb.WriteString("  const svc = new Service_")
		sb.WriteString(id)
		sb.WriteString("(MOD_WEIGHT);\n")
		sb.WriteString("  let v = svc.run(1) + MOD_WEIGHT;\n")
		if i > 0 {
			sb.WriteString("  v += prevW1;\n")
		}
		if i > 7 {
			sb.WriteString("  v += (prevScore2(1) & 7);\n")
		}
		sb.WriteString("  return v;\n")
		sb.WriteString("}\n")
		sb.WriteString("export const INIT_VAL = MOD_WEIGHT;\n")
		add("/dist/pkg/mod_"+id+".js", sb.String())
		expected += float64((i % 11) + 1)
	}

	// Build the root entrypoint importing modules and accumulating a deterministic checksum.
	var mainSrc strings.Builder
	mainSrc.Grow(16 * 1024)
	mainSrc.WriteString("import { bootSeq, RUNTIME_TAG } from './builtin.js';\n")
	for i := range modCount {
		id := strconv.Itoa(i)
		mainSrc.WriteString("import { INIT_VAL as v_")
		mainSrc.WriteString(id)
		mainSrc.WriteString(" } from './pkg/mod_")
		mainSrc.WriteString(id)
		mainSrc.WriteString(".js';\n")
	}
	mainSrc.WriteString("export const total = bootSeq + RUNTIME_TAG.length")
	for i := range modCount {
		mainSrc.WriteString(" + v_")
		mainSrc.WriteString(strconv.Itoa(i))
	}
	mainSrc.WriteString(";\n")
	add("/dist/main.js", mainSrc.String())

	// bootSeq increments once per stdlib module (8) and RUNTIME_TAG.length is 19.
	g.expectedTotal = float64(stdCount) + float64(len("goscript-runtime-v1")) + expected
	return g
}

// newESMBenchSession configures a plugin-style IsoJS session for startup benchmarks.
func newESMBenchSession(resolver engine.ModuleResolver) *engine.Session {
	heap := uint64(256 << 20)
	return engine.NewSessionWithConfig(engine.SessionConfig{
		Stdout:               io.Discard,
		Stderr:               io.Discard,
		DefineGlobalThis:     true,
		AllowDynamicFunction: true,
		Limits: vm.Limits{
			MaxHeapBytes:              &heap,
			Collect:                   true,
			AllowCircular:             true,
			AllowFunctionConstructors: true,
		},
		ModuleResolver: resolver,
	})
}

// readFileResolver mimics fs.ReadFile + string(data) as used by host plugin resolvers.
func (g *esmBenchGraph) readFileResolver(reads *int64) engine.ModuleResolver {
	return func(referrer, specifier string) (engine.ModuleSource, error) {
		*reads++
		id := engine.ResolvePathSpecifier(referrer, specifier)
		data, ok := g.raw[id]
		if !ok {
			return engine.ModuleSource{}, errors.New("module not found: " + id)
		}
		buf := make([]byte, len(data))
		copy(buf, data)
		return engine.ModuleSource{ID: id, Source: string(buf)}, nil
	}
}

// inMemoryResolver returns pre-allocated strings directly to isolate engine and VM cost.
func (g *esmBenchGraph) inMemoryResolver(reads *int64) engine.ModuleResolver {
	return func(referrer, specifier string) (engine.ModuleSource, error) {
		*reads++
		id := engine.ResolvePathSpecifier(referrer, specifier)
		src, ok := g.files[id]
		if !ok {
			return engine.ModuleSource{}, errors.New("module not found: " + id)
		}
		return engine.ModuleSource{ID: id, Source: src}, nil
	}
}

// TestESMGraphStartup verifies that the synthetic multi-module benchmark graph
// boots cleanly and produces the expected checksum.
func TestESMGraphStartup(t *testing.T) {
	// Build a compact graph and verify both resolver styles produce the expected checksum.
	g := buildESMBenchGraph(60)
	for _, tc := range []struct {
		name     string
		resolver func(*int64) engine.ModuleResolver
	}{
		{name: "ReadFile", resolver: g.readFileResolver},
		{name: "InMemory", resolver: g.inMemoryResolver},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads int64
			sess := newESMBenchSession(tc.resolver(&reads))
			ns, err := sess.ImportModule(t.Context(), "/dist/main.js")
			if err != nil {
				t.Fatalf("ImportModule failed: %v", err)
			}
			got, err := sess.VM().Get(ns.Obj(), sess.VM().Atoms.Intern("total"))
			if err != nil {
				t.Fatalf("get total failed: %v", err)
			}
			if got.Kind != vm.KindNum || got.Num != g.expectedTotal {
				t.Fatalf("total = %v, want %v", got, g.expectedTotal)
			}
		})
	}
}

// BenchmarkESMGraphStartup measures wall time, allocations, resolver reads, and
// live heap size when booting a 300-module GoScript-shaped ES module graph.
func BenchmarkESMGraphStartup(b *testing.B) {
	g := buildESMBenchGraph(300)
	for _, tc := range []struct {
		name     string
		resolver func(*int64) engine.ModuleResolver
	}{
		{name: "ReadFileResolver", resolver: g.readFileResolver},
		{name: "InMemoryResolver", resolver: g.inMemoryResolver},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var totalReads int64
			var lastSess *engine.Session
			ctx := context.Background()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				var reads int64
				sess := newESMBenchSession(tc.resolver(&reads))
				ns, err := sess.ImportModule(ctx, "/dist/main.js")
				if err != nil {
					b.Fatalf("ImportModule failed: %v", err)
				}
				got, err := sess.VM().Get(ns.Obj(), sess.VM().Atoms.Intern("total"))
				if err != nil || got.Kind != vm.KindNum || got.Num != g.expectedTotal {
					b.Fatalf("total = %v (err=%v), want %v", got, err, g.expectedTotal)
				}
				totalReads += reads
				lastSess = sess
			}
			b.StopTimer()
			b.ReportMetric(float64(totalReads)/float64(b.N), "reads/op")
			runtime.GC()
			runtime.GC()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			b.ReportMetric(float64(ms.HeapAlloc)/(1<<20), "live-MB")
			b.ReportMetric(float64(ms.HeapInuse)/(1<<20), "inuse-MB")
			runtime.KeepAlive(lastSess)
		})
	}
}
