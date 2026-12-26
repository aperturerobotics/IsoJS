package web

import "testing"

func BenchmarkIsHeaderToken(b *testing.B) {
	names := []string{
		"content-type",
		"x-forwarded-for",
		"cache-control",
		"accept-encoding",
		"authorization",
		"x-custom-request-id-123",
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, n := range names {
			if !isHeaderToken(n) {
				b.Fatal(n)
			}
		}
	}
}

func BenchmarkHeaderEntries(b *testing.B) {
	list := []Pair{
		{Name: "x-request-id", Value: "abc-123"},
		{Name: "content-type", Value: "application/json"},
		{Name: "cache-control", Value: "no-cache"},
		{Name: "set-cookie", Value: "a=1; Path=/"},
		{Name: "accept", Value: "application/json"},
		{Name: "cache-control", Value: "no-store"},
		{Name: "set-cookie", Value: "b=2; Path=/"},
		{Name: "content-length", Value: "1024"},
	}
	b.ReportAllocs()
	for b.Loop() {
		out := HeaderEntries(list)
		if len(out) != 7 {
			b.Fatal(len(out))
		}
	}
}

func TestHeaderEntriesOrderAndJoinWave99(t *testing.T) {
	in := []Pair{
		{Name: "x-b", Value: "1"},
		{Name: "set-cookie", Value: "c1=1"},
		{Name: "x-a", Value: "first"},
		{Name: "x-a", Value: "second"},
		{Name: "set-cookie", Value: "c2=2"},
	}
	got := HeaderEntries(in)
	want := []Pair{
		{Name: "x-a", Value: "first, second"},
		{Name: "x-b", Value: "1"},
		{Name: "set-cookie", Value: "c1=1"},
		{Name: "set-cookie", Value: "c2=2"},
	}
	if len(got) != len(want) {
		t.Fatalf("len %d != %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("[%d] got %+v, want %+v", i, got[i], want[i])
		}
	}
	if !isHeaderToken("content-type") || isHeaderToken("") || isHeaderToken("bad header") {
		t.Fatal("isHeaderToken mismatch")
	}
}
