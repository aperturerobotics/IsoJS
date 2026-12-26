package sessions

import "testing"

func BenchmarkNewHomeQueueAndClose(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		q := newHomeQueue()
		q.close()
	}
}

func BenchmarkHomeQueueTryRecvEmpty(b *testing.B) {
	q := newHomeQueue()
	defer q.close()
	b.ReportAllocs()
	for b.Loop() {
		if _, ok, closed := q.tryRecv(); ok || closed {
			b.Fatal("expected empty open")
		}
	}
}

func TestHomeQueueStateTransitionsWave98(t *testing.T) {
	q := newHomeQueue()
	if _, ok, closed := q.tryRecv(); ok || closed {
		t.Fatalf("expected empty open, got ok=%v closed=%v", ok, closed)
	}
	if !q.send(toHomeMsg{kind: toHomeBack}) {
		t.Fatal("send failed")
	}
	msg, ok, closed := q.tryRecv()
	if !ok || closed || msg.kind != toHomeBack {
		t.Fatalf("unexpected recv: %+v ok=%v closed=%v", msg, ok, closed)
	}
	if _, ok, closed := q.tryRecv(); ok || closed {
		t.Fatalf("expected empty open after drain, got ok=%v closed=%v", ok, closed)
	}
	q.close()
	if _, ok, closed := q.tryRecv(); ok || !closed {
		t.Fatalf("expected closed, got ok=%v closed=%v", ok, closed)
	}
}
