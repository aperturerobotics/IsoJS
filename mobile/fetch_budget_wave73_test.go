package mobile

import (
	"testing"
	"time"
)

func BenchmarkFetchBudgetAdmitRelease(b *testing.B) {
	now := time.Unix(1_700_000_000, 0)
	fb := &FetchBudget{now: func() time.Time {
		now = now.Add(time.Second)
		return now
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if rej := fb.Admit(); rej != nil {
			b.Fatal(rej)
		}
		fb.Release()
	}
}

func BenchmarkFetchBudgetRejectInFlight(b *testing.B) {
	now := time.Unix(1_700_000_000, 0)
	fb := &FetchBudget{
		inFlight: MaxInFlight,
		now:      func() time.Time { return now },
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if rej := fb.Admit(); rej == nil {
			b.Fatal("expected rejection")
		}
	}
}
