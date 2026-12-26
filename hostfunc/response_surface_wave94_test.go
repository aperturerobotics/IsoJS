package hostfunc

import (
	"context"
	"testing"
)

type noopHTTPBody struct{}

func (noopHTTPBody) NextChunk(context.Context) ([]byte, bool, *HostValue) { return nil, false, nil }
func (noopHTTPBody) Cancel(HostValue)                                     {}

func BenchmarkResponseSurfaceBodyUsedLocked(b *testing.B) {
	resp := NewStreamingResponse(200, noopHTTPBody{})
	surf := resp.Surface("https://example.com")
	b.ReportAllocs()
	for b.Loop() {
		_ = surf.BodyUsed.CallSync(nil, nil)
		_ = surf.Body.Locked.CallSync(nil, nil)
	}
}
