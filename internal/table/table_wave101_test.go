package table

import (
	"strconv"
	"testing"
)

func BenchmarkTableFindString256(b *testing.B) {
	tbl := make([]Entry[string, int], 256)
	for i := range tbl {
		k := strconv.Itoa(1000 + i)
		tbl[i] = Entry[string, int]{Key: k, Val: i}
	}
	keys := []string{"1000", "1064", "1128", "1192", "1255", "9999"}
	b.ReportAllocs()
	for b.Loop() {
		hits := 0
		for _, k := range keys {
			if _, ok := Find(tbl, k); ok {
				hits++
			}
		}
		if hits != 5 {
			b.Fatal(hits)
		}
	}
}

func BenchmarkTableFindInt256(b *testing.B) {
	tbl := make([]Entry[int, int], 256)
	for i := range tbl {
		tbl[i] = Entry[int, int]{Key: i * 3, Val: i}
	}
	keys := []int{0, 192, 384, 576, 765, 999}
	b.ReportAllocs()
	for b.Loop() {
		hits := 0
		for _, k := range keys {
			if _, ok := Find(tbl, k); ok {
				hits++
			}
		}
		if hits != 5 {
			b.Fatal(hits)
		}
	}
}

func TestTableFindWave101(t *testing.T) {
	tbl := []Entry[int, string]{
		{Key: 2, Val: "two"},
		{Key: 5, Val: "five"},
		{Key: 9, Val: "nine"},
	}
	for _, e := range tbl {
		v, ok := Find(tbl, e.Key)
		if !ok || v != e.Val {
			t.Fatalf("Find(%d) = (%q, %v)", e.Key, v, ok)
		}
	}
	for _, miss := range []int{0, 3, 10} {
		if _, ok := Find(tbl, miss); ok {
			t.Fatalf("Find(%d) unexpectedly hit", miss)
		}
	}
	if _, ok := Find([]Entry[int, string](nil), 1); ok {
		t.Fatal("empty table hit")
	}
}
