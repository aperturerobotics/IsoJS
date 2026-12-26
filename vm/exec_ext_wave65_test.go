package vm

import (
	"strings"
	"testing"
)

func BenchmarkCopyEnumerableString128(b *testing.B) {
	v := New(RunHost{}, Limits{}, NewStrings())
	s := v.StrVal(strings.Repeat("abcdefgh", 16))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst := v.NewObject()
		if _, isErr := v.copyEnumerable(dst, s, keySet{}, 0); isErr {
			b.Fatal("unexpected error")
		}
	}
}

func TestCopyEnumerableStringCases(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	var excl keySet
	excl.add(v.Atoms.Intern("1"))
	dst := v.NewObject()
	if _, isErr := v.copyEnumerable(dst, v.StrVal("abc"), excl, 0); isErr {
		t.Fatal("copyEnumerable ASCII failed")
	}
	if val, err := v.Get(dst, v.Atoms.Intern("0")); err != nil || v.Text(val.Str()) != "a" {
		t.Fatalf("expected '0' == 'a', got %v %v", val, err)
	}
	if _, ok := v.Heap.Get(dst).Props.Get(v.Atoms.Intern("1")); ok {
		t.Fatalf("expected excluded key '1' to be absent")
	}
	if val, err := v.Get(dst, v.Atoms.Intern("2")); err != nil || v.Text(val.Str()) != "c" {
		t.Fatalf("expected '2' == 'c', got %v %v", val, err)
	}

	dst2 := v.NewObject()
	if _, isErr := v.copyEnumerable(dst2, v.StrVal("é😀"), keySet{}, 0); isErr {
		t.Fatal("copyEnumerable non-ASCII failed")
	}
	if len(v.Heap.Get(dst2).Props.List) != 3 {
		t.Fatalf("expected 3 UTF-16 units for 'é😀', got %d", len(v.Heap.Get(dst2).Props.List))
	}
}
