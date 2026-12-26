package vm

import "testing"

func BenchmarkSaveRestoreSnapshot(b *testing.B) {
	v := NewDefault()
	b.ReportAllocs()
	for b.Loop() {
		blob, err := v.SaveSnapshot()
		if err != nil {
			b.Fatal(err)
		}
		v2 := NewDefault()
		if err := v2.RestoreSnapshot(blob, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRestoreSnapshotBadHeader(b *testing.B) {
	v := NewDefault()
	bad := []byte("not-a-snap")
	b.ReportAllocs()
	for b.Loop() {
		if err := v.RestoreSnapshot(bad, nil); err == nil {
			b.Fatal("expected error")
		}
	}
}
