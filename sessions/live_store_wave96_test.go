package sessions

import "testing"

func BenchmarkReclaimLocalFns64(b *testing.B) {
	id := nextLiveID()
	registerLiveStore(id)
	defer unregisterLiveStore(id)
	reclaimed := make([]reclaimedLocalFn, 64)
	noop := func(*HostCtx, Args) (Val, error) { return Val{}, nil }
	b.ReportAllocs()
	for b.Loop() {
		for i := range 64 {
			slot, gen, ok := insertLocalFn(id, noop)
			if !ok {
				b.Fatal("insert failed")
			}
			reclaimed[i] = reclaimedLocalFn{liveID: id, slot: slot, generation: gen}
		}
		reclaimLocalFns(reclaimed)
	}
}
