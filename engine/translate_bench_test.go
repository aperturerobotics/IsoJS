package engine

import (
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

func BenchmarkTranslateProgram(b *testing.B) {
	unit := "function calc(obj, arr) { let s = obj.alpha + obj.beta + obj.gamma; for (let i = 0; i < arr.length; i++) { s += arr[i].value + obj.alpha; } return s; }\n"
	src := strings.Repeat(unit, 30)
	atoms := compiler.NewStrings()
	prog, cerr := compiler.Compile(src, false, atoms)
	if cerr != nil {
		b.Fatalf("Compile failed: %v", cerr)
	}
	v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		vp, err := TranslateProgram(v, prog, atoms)
		if err != nil || vp == nil {
			b.Fatalf("TranslateProgram failed: %v", err)
		}
	}
}

// buildLargeBundleSource builds a deterministic multi-megabyte GoScript-shaped
// ES module bundle for benchmarking end-to-end compile and translate costs.
func buildLargeBundleSource(modules int) string {
	var sb strings.Builder
	sb.Grow(modules * 4500)
	sb.WriteString("const $g = { seq: 0 };\n")
	sb.WriteString("class $Base { constructor(id) { this.id = id; } describe(p) { return `${p}:${this.id}`; } }\n")
	for i := range modules {
		id := itoa(i)
		sb.WriteString("const $doc_")
		sb.WriteString(id)
		sb.WriteString(" = `payload_")
		sb.WriteString(id)
		sb.WriteString("_0123456789_abcdefghijklmnopqrstuvwxyz_ABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789_abcdefghijklmnopqrstuvwxyz`;\n")
		sb.WriteString("const $tbl_")
		sb.WriteString(id)
		sb.WriteString(" = [")
		for k := range 16 {
			if k > 0 {
				sb.WriteByte(44)
			}
			ks := itoa(k)
			sb.WriteString("{ idx: ")
			sb.WriteString(ks)
			sb.WriteString(", key: \"k_")
			sb.WriteString(id)
			sb.WriteString("_")
			sb.WriteString(ks)
			sb.WriteString("\", vals: [")
			sb.WriteString(ks)
			sb.WriteString(", ")
			sb.WriteString(itoa(k + 1))
			sb.WriteString(", ")
			sb.WriteString(itoa(k*2 + 1))
			sb.WriteString("], note: `n_")
			sb.WriteString(id)
			sb.WriteString("_")
			sb.WriteString(ks)
			sb.WriteString("` }")
		}
		sb.WriteString("];\n")
		sb.WriteString("class $Svc_")
		sb.WriteString(id)
		sb.WriteString(" extends $Base {\n")
		sb.WriteString("  constructor(ctx) { super(")
		sb.WriteString(id)
		sb.WriteString("); this.ctx = ctx; }\n")
		sb.WriteString("  compute(req, items) {\n")
		sb.WriteString("    let acc = 0;\n")
		sb.WriteString("    const rows = [...$tbl_")
		sb.WriteString(id)
		sb.WriteString(", ...(items || [])];\n")
		sb.WriteString("    for (let j = 0; j < rows.length; j++) {\n")
		sb.WriteString("      const r = rows[j];\n")
		sb.WriteString("      acc += r.vals[0] + r.vals[1] * 2 + r.vals[2];\n")
		sb.WriteString("      const msg = `svc=")
		sb.WriteString(id)
		sb.WriteString(" row=${r.key} acc=${acc} doc=${$doc_")
		sb.WriteString(id)
		sb.WriteString("}`;\n")
		sb.WriteString("      if (this.ctx && this.ctx.log) this.ctx.log(msg);\n")
		sb.WriteString("    }\n")
		sb.WriteString("    return { acc, label: super.describe(\"run\") };\n")
		sb.WriteString("  }\n")
		sb.WriteString("}\n")
		sb.WriteString("export function run_")
		sb.WriteString(id)
		sb.WriteString("(ctx, req) { const s = new $Svc_")
		sb.WriteString(id)
		sb.WriteString("(ctx); return s.compute(req, $tbl_")
		sb.WriteString(id)
		sb.WriteString(").acc; }\n")
	}
	return sb.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte(48 + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// BenchmarkCompileAndTranslateLargeBundle benchmarks compiling and lowering a
// multi-megabyte ES module bundle into a vm.Program.
func BenchmarkCompileAndTranslateLargeBundle(b *testing.B) {
	src := buildLargeBundleSource(1200)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		atoms := compiler.NewStrings()
		prog, cerr := compiler.CompileESModule(src, false, atoms)
		if cerr != nil {
			b.Fatalf("CompileESModule failed: %v", cerr)
		}
		v := vm.New(vm.RunHost{}, vm.Limits{}, vm.NewStrings())
		vp, err := TranslateProgram(v, prog, atoms)
		if err != nil || vp == nil {
			b.Fatalf("TranslateProgram failed: %v", err)
		}
	}
}
