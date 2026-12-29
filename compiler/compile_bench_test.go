package compiler

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// buildLargeBundle generates a deterministic multi-megabyte GoScript-shaped
// JavaScript ES module bundle with heavy template literals, array/object
// literals, classes, member chains, call arguments, closures, and control flow.
func buildLargeBundle(modules int) string {
	// Pre-size the builder for roughly 14 KB per generated module block.
	var sb strings.Builder
	sb.Grow(modules * 14500)

	// Emit a shared runtime prelude mimicking GoScript helpers and tag functions.
	sb.WriteString("const $g = { seq: 0, tags: [], pool: new Map() };\n")
	sb.WriteString("function $tag(strings, ...vals) { let out = strings[0]; for (let i = 0; i < vals.length; i++) out += String(vals[i]) + strings[i + 1]; return out; }\n")
	sb.WriteString("class $BaseRecord {\n")
	sb.WriteString("  constructor(id, kind, meta) { this.id = id; this.kind = kind; this.meta = meta; this.flags = 0; }\n")
	sb.WriteString("  get label() { return `${this.kind}:${this.id}`; }\n")
	sb.WriteString("  describe(prefix) { return `${prefix}/${this.kind}#${this.id}`; }\n")
	sb.WriteString("}\n")

	// Emit repeated module units with distinct identifiers, classes, templates, and literals.
	for i := range modules {
		id := strconv.Itoa(i)
		sb.WriteString("const $doc_")
		sb.WriteString(id)
		sb.WriteString(" = `module_")
		sb.WriteString(id)
		sb.WriteString(": header payload with embedded schema and metadata\\n")
		sb.WriteString("section.alpha = 100; section.beta = 200; section.gamma = 300;\\n")
		sb.WriteString("description: generated GoScript-shaped bundle text block for compiler memory profiling and template literal scanning across many lines and repeated segments ")
		sb.WriteString(id)
		sb.WriteString("`;\n")

		sb.WriteString("const $plain_")
		sb.WriteString(id)
		sb.WriteString(" = `plain_no_escape_template_payload_block_")
		sb.WriteString(id)
		sb.WriteString("_0123456789_abcdefghijklmnopqrstuvwxyz_ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789_abcdefghijklmnopqrstuvwxyz_ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789_abcdefghijklmnopqrstuvwxyz_ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789_abcdefghijklmnopqrstuvwxyz_ABCDEFGHIJKLMNOPQRSTUVWXYZ`;\n")

		sb.WriteString("const $tbl_")
		sb.WriteString(id)
		sb.WriteString(" = [")
		for k := range 24 {
			if k > 0 {
				sb.WriteString(",")
			}
			ks := strconv.Itoa(k)
			sb.WriteString("{ idx: ")
			sb.WriteString(ks)
			sb.WriteString(", key: \"k_")
			sb.WriteString(id)
			sb.WriteString("_")
			sb.WriteString(ks)
			sb.WriteString("\", vals: [")
			sb.WriteString(ks)
			sb.WriteString(",")
			sb.WriteString(strconv.Itoa(k + 1))
			sb.WriteString(",")
			sb.WriteString(strconv.Itoa(k*2 + 3))
			sb.WriteString(",")
			sb.WriteString(strconv.Itoa(k*3 + 7))
			sb.WriteString("], note: `item_")
			sb.WriteString(id)
			sb.WriteString("_")
			sb.WriteString(ks)
			sb.WriteString("` }")
		}
		sb.WriteString("];\n")

		sb.WriteString("class $Svc_")
		sb.WriteString(id)
		sb.WriteString(" extends $BaseRecord {\n")
		sb.WriteString("  cache = new Map();\n")
		sb.WriteString("  constructor(ctx, opts) {\n")
		sb.WriteString("    super(")
		sb.WriteString(id)
		sb.WriteString(", \"svc_")
		sb.WriteString(id)
		sb.WriteString("\", { ctx, opts, doc: $doc_")
		sb.WriteString(id)
		sb.WriteString(", plain: $plain_")
		sb.WriteString(id)
		sb.WriteString(" });\n")
		sb.WriteString("    this.ctx = ctx;\n")
		sb.WriteString("    this.opts = opts || { retries: 3, timeout: 5000, mode: \"fast\" };\n")
		sb.WriteString("  }\n")
		sb.WriteString("  compute(req, items, extra) {\n")
		sb.WriteString("    const { id: reqId, tag: reqTag = \"def\", nested: { depth = 1, flags = 0 } = {} } = req;\n")
		sb.WriteString("    let acc = this.opts.retries + depth + flags;\n")
		sb.WriteString("    var scratch = 0;\n")
		sb.WriteString("    const rows = [...$tbl_")
		sb.WriteString(id)
		sb.WriteString(", ...(items || [])];\n")
		sb.WriteString("    for (let j = 0; j < rows.length; j++) {\n")
		sb.WriteString("      const row = rows[j];\n")
		sb.WriteString("      const v = row.vals[0] + row.vals[1] * 2 + row.vals[2] - row.vals[3];\n")
		sb.WriteString("      acc += v + (row.idx & 7);\n")
		sb.WriteString("      scratch = scratch + (row.idx ^ j);\n")
		sb.WriteString("      const msg = `svc=")
		sb.WriteString(id)
		sb.WriteString(" req=${reqId} tag=${reqTag} row=${row.key} val=${v} depth=${depth}`;\n")
		sb.WriteString("      const tagged = $tag`t_")
		sb.WriteString(id)
		sb.WriteString(":${reqId}/${row.key}=${v}`;\n")
		sb.WriteString("      if (this.ctx && this.ctx.registry && this.ctx.registry.entries) {\n")
		sb.WriteString("        this.cache.set(row.key, { msg, tagged, v, extra: extra?.code ?? 0 });\n")
		sb.WriteString("      }\n")
		sb.WriteString("    }\n")
		sb.WriteString("    return { acc, scratch, label: super.describe(\"run\"), count: this.cache.size };\n")
		sb.WriteString("  }\n")
		sb.WriteString("  dispatch(op, a, b, c) {\n")
		sb.WriteString("    switch (op) {\n")
		sb.WriteString("      case \"add\": return a + b + c;\n")
		sb.WriteString("      case \"mul\": return a * b + c;\n")
		sb.WriteString("      case \"mix\": return (a ^ b) + (c << 1);\n")
		sb.WriteString("      default: return a - b + c;\n")
		sb.WriteString("    }\n")
		sb.WriteString("  }\n")
		sb.WriteString("}\n")

		sb.WriteString("function $helper_")
		sb.WriteString(id)
		sb.WriteString("(a, b, c, d) {\n")
		sb.WriteString("  const local = [a, b, c, d, a + b, b + c, c + d, d + a];\n")
		sb.WriteString("  const fn = (x, y) => ({ sum: x + y + local[0], diff: x - y + local[1], text: `${x}:${y}:${local[2]}:${local[3]}` });\n")
		sb.WriteString("  try {\n")
		sb.WriteString("    let total = 0;\n")
		sb.WriteString("    for (const item of local) {\n")
		sb.WriteString("      const res = fn(item, d);\n")
		sb.WriteString("      total += res.sum + res.diff + res.text.length;\n")
		sb.WriteString("    }\n")
		sb.WriteString("    return total;\n")
		sb.WriteString("  } catch (err) {\n")
		sb.WriteString("    return err ? err.message.length : -1;\n")
		sb.WriteString("  }\n")
		sb.WriteString("}\n")

		sb.WriteString("export function run_")
		sb.WriteString(id)
		sb.WriteString("(ctx, req) {\n")
		sb.WriteString("  const svc = new $Svc_")
		sb.WriteString(id)
		sb.WriteString("(ctx, req.opts);\n")
		sb.WriteString("  const r1 = svc.compute(req, $tbl_")
		sb.WriteString(id)
		sb.WriteString(", { code: ")
		sb.WriteString(id)
		sb.WriteString(" });\n")
		sb.WriteString("  const r2 = svc.dispatch(req.op || \"add\", r1.acc, r1.scratch, r1.count);\n")
		sb.WriteString("  return r2 + $helper_")
		sb.WriteString(id)
		sb.WriteString("(r1.acc, r1.scratch, r1.count, ")
		sb.WriteString(id)
		sb.WriteString(");\n")
		sb.WriteString("}\n")
	}

	return sb.String()
}

// BenchmarkCompileLargeBundle benchmarks compiling a ~2.6 MB GoScript-shaped ES module bundle.
func BenchmarkCompileLargeBundle(b *testing.B) {
	// Generate the synthetic multi-megabyte bundle once outside the timed loop.
	src := buildLargeBundle(600)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()

	// Warm up one compile and collect baseline memory stats.
	if _, err := CompileESModule(src, false, NewStrings()); err != nil {
		b.Fatalf("warmup compile failed: %v", err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var peakInuse uint64
	var iters int

	// Time repeated compilations and track heap metrics.
	b.ResetTimer()
	for b.Loop() {
		prog, err := CompileESModule(src, false, NewStrings())
		if err != nil {
			b.Fatalf("compile failed: %v", err)
		}
		if len(prog.Protos) == 0 {
			b.Fatal("empty program")
		}
		iters++
	}
	b.StopTimer()

	// Report GC cycle count and peak heap-in-use metrics.
	runtime.ReadMemStats(&after)
	peakInuse = max(before.HeapInuse, after.HeapInuse)
	if iters > 0 {
		b.ReportMetric(float64(after.NumGC-before.NumGC)/float64(iters), "gc/op")
		b.ReportMetric(float64(peakInuse)/(1024*1024), "heap-inuse-MB")
		b.ReportMetric(float64(after.NextGC)/(1024*1024), "next-gc-MB")
	}
}
