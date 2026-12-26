package regex

import "testing"

func benchPairs256() []uint32 {
	pairs := make([]uint32, 512)
	for i := 0; i < 256; i++ {
		base := uint32(i * 16)
		pairs[2*i] = base
		pairs[2*i+1] = base + 7
	}
	return pairs
}

func BenchmarkCPSetFromPairs256(b *testing.B) {
	pairs := benchPairs256()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := cpSetFromPairs(pairs)
		if len(s.ivs) != 256 {
			b.Fatal("unexpected len")
		}
	}
}

func BenchmarkCPSetContains256(b *testing.B) {
	s := cpSetFromPairs(benchPairs256())
	b.ReportAllocs()
	var hits int
	for i := 0; i < b.N; i++ {
		for cp := uint32(0); cp < 4096; cp += 17 {
			if s.contains(cp) {
				hits++
			}
		}
	}
	if hits == 0 {
		b.Fatal("unexpected")
	}
}

func BenchmarkCPSetInverted256(b *testing.B) {
	s := cpSetFromPairs(benchPairs256())
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		inv := s.inverted()
		if len(inv.ivs) == 0 {
			b.Fatal("unexpected")
		}
	}
}

func BenchmarkCPSetRemove256(b *testing.B) {
	base := cpSetFromPairs(benchPairs256())
	subPairs := make([]uint32, 256)
	for i := 0; i < 128; i++ {
		subPairs[2*i] = uint32(i*32 + 2)
		subPairs[2*i+1] = uint32(i*32 + 5)
	}
	sub := cpSetFromPairs(subPairs)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := base.clone()
		s.remove(sub)
		if len(s.ivs) == 0 {
			b.Fatal("unexpected")
		}
	}
}

func TestCPSetWave109Equivalence(t *testing.T) {
	// Adjacent and unsorted pairs must still merge identically.
	s := cpSetFromPairs([]uint32{10, 12, 13, 15, 2, 4, 3, 6})
	want := []interval{{2, 6}, {10, 15}}
	if len(s.ivs) != len(want) {
		t.Fatalf("got %v, want %v", s.ivs, want)
	}
	for i := range want {
		if s.ivs[i] != want[i] {
			t.Fatalf("got %v, want %v", s.ivs, want)
		}
	}
	for cp := uint32(0); cp <= 20; cp++ {
		got := s.contains(cp)
		in := (cp >= 2 && cp <= 6) || (cp >= 10 && cp <= 15)
		if got != in {
			t.Fatalf("contains(%d) = %v, want %v", cp, got, in)
		}
	}

	// remove must match intersect(o.inverted()) across boundary splits.
	base := cpSetFromPairs([]uint32{0, 10, 20, 30, 40, 50})
	sub := cpSetFromPairs([]uint32{0, 2, 5, 7, 10, 25, 42, 48})
	got := base.clone()
	got.remove(sub)
	ref := base.clone()
	ref.intersect(sub.inverted())
	if len(got.ivs) != len(ref.ivs) {
		t.Fatalf("remove got %v, want %v", got.ivs, ref.ivs)
	}
	for i := range ref.ivs {
		if got.ivs[i] != ref.ivs[i] {
			t.Fatalf("remove got %v, want %v", got.ivs, ref.ivs)
		}
	}
}
