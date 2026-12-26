package hostfunc

import (
	"context"
	"testing"
)

type wave97ConstPoller struct {
	data  []byte
	limit int
	n     int
}

func (p *wave97ConstPoller) NextChunk(context.Context) ([]byte, bool, *HostValue) {
	return nil, false, nil
}

func (p *wave97ConstPoller) Cancel(HostValue) {}

func (p *wave97ConstPoller) PollChunk(func()) ([]byte, bool, *HostValue, bool) {
	if p.n >= p.limit {
		return nil, false, nil, true
	}
	p.n++
	return p.data, true, nil, true
}

func BenchmarkTeeAlternating64(b *testing.B) {
	payload := []byte("chunk-payload-1234567890")
	b.ReportAllocs()
	for b.Loop() {
		src := &wave97ConstPoller{data: payload, limit: 64}
		t := &tee{source: sourceOf(src)}
		h0 := half{t: t, side: 0}
		h1 := half{t: t, side: 1}
		for range 64 {
			c0, ok0 := h0.poll(nil)
			c1, ok1 := h1.poll(nil)
			if !ok0 || !ok1 || !c0.isData() || !c1.isData() {
				b.Fatal("unexpected chunk")
			}
		}
		c0, ok0 := h0.poll(nil)
		c1, ok1 := h1.poll(nil)
		if !ok0 || !ok1 || !c0.end || !c1.end {
			b.Fatal("expected end")
		}
	}
}

func BenchmarkTeeBursty64(b *testing.B) {
	payload := []byte("chunk-payload-1234567890")
	b.ReportAllocs()
	for b.Loop() {
		src := &wave97ConstPoller{data: payload, limit: 64}
		t := &tee{source: sourceOf(src)}
		h0 := half{t: t, side: 0}
		h1 := half{t: t, side: 1}
		for range 8 {
			for range 8 {
				c0, ok0 := h0.poll(nil)
				if !ok0 || !c0.isData() {
					b.Fatal("unexpected h0")
				}
			}
			for range 8 {
				c1, ok1 := h1.poll(nil)
				if !ok1 || !c1.isData() {
					b.Fatal("unexpected h1")
				}
			}
		}
		c0, _ := h0.poll(nil)
		c1, _ := h1.poll(nil)
		if !c0.end || !c1.end {
			b.Fatal("expected end")
		}
	}
}

type wave97PullBody struct {
	data []byte
}

func (p *wave97PullBody) NextChunk(context.Context) ([]byte, bool, *HostValue) {
	return p.data, true, nil
}

func (p *wave97PullBody) Cancel(HostValue) {}

func BenchmarkPulledBodyPullAndPoll(b *testing.B) {
	pb := &pulledBody{
		body: &wave97PullBody{data: []byte("abc")},
		ctx:  context.Background(),
		stop: func() {},
	}
	b.ReportAllocs()
	for b.Loop() {
		pb.pull()
		c, ok := pb.poll(nil)
		if !ok || !c.isData() {
			b.Fatal("expected chunk")
		}
	}
}

func TestTeeAndPulledBodyWave97(t *testing.T) {
	src := &wave97ConstPoller{data: []byte("hi"), limit: 4}
	tp := &tee{source: sourceOf(src)}
	h0 := half{t: tp, side: 0}
	h1 := half{t: tp, side: 1}
	for range 2 {
		c0, ok := h0.poll(nil)
		if !ok || string(c0.data) != "hi" {
			t.Fatalf("h0: %+v %v", c0, ok)
		}
	}
	for range 2 {
		c1, ok := h1.poll(nil)
		if !ok || string(c1.data) != "hi" {
			t.Fatalf("h1: %+v %v", c1, ok)
		}
	}
	h0.cancel(HostValue{})
	h1.cancel(HostValue{})
	c0, ok0 := h0.poll(nil)
	c1, ok1 := h1.poll(nil)
	if !ok0 || !ok1 || !c0.end || !c1.end {
		t.Fatalf("expected end after both cancel: %+v %+v", c0, c1)
	}
}
