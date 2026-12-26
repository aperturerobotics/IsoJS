package replay

import "testing"

func BenchmarkReplayRenderedInto(b *testing.B) {
	c := NewChecks()
	ops := []CheckOp{
		{Op: "beginRenderPass", Key: "hud", Targets: []string{"main", "overlay"}},
		{Op: "draw"},
		{Op: "beginRenderPass", Key: "main", Targets: []string{"main"}},
	}
	dst := make([]string, 0, 4)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.RenderedInto(ops, &dst)
	}
}

func TestReplayRenderedIntoSmallAndLarge(t *testing.T) {
	c := NewChecks()
	ops := []CheckOp{
		{Op: "beginRenderPass", Key: "c", Targets: []string{"b", "a", "b"}},
	}
	var dst []string
	c.RenderedInto(ops, &dst)
	if len(dst) != 3 || dst[0] != "a" || dst[1] != "b" || dst[2] != "c" {
		t.Fatalf("RenderedInto small = %v", dst)
	}
	// >8 keys exercises map fallback path
	var many []string
	for i := 0; i < 12; i++ {
		many = append(many, string(rune('a'+i)), string(rune('a'+i)))
	}
	c.RenderedInto([]CheckOp{{Op: "draw", Targets: many}}, &dst)
	if len(dst) != 12 || dst[0] != "a" || dst[11] != "l" {
		t.Fatalf("RenderedInto large = %v", dst)
	}
}
