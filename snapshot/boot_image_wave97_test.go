package snapshot

import (
	"strconv"
	"testing"
)

func makeWave97BootImage(globals int, objs int) *BootImage {
	atoms := NewStrings()
	gmap := make(map[Atom]Value, globals)
	for i := range globals {
		a := atoms.Intern("g" + strconv.Itoa(i))
		gmap[a] = NumValue(float64(i))
	}
	heapObjs := make([]Obj, objs)
	for i := range objs {
		heapObjs[i] = Obj{
			Props: map[Atom]PropSlot{
				Atom(i): {Value: NumValue(float64(i))},
			},
		}
	}
	return &BootImage{
		Atoms:     atoms,
		HeapObjs:  heapObjs,
		GlobalMap: gmap,
		Digest:    "wave97-digest",
	}
}

func BenchmarkBootImageNewVM(b *testing.B) {
	img := makeWave97BootImage(128, 32)
	b.ReportAllocs()
	for b.Loop() {
		vm := img.NewVM(BareRunHost(), Limits{})
		if len(vm.GlobalMap) != 128 {
			b.Fatal(len(vm.GlobalMap))
		}
	}
}

func TestBootImageNewVMGlobalMapIsolationWave97(t *testing.T) {
	img := makeWave97BootImage(8, 2)
	vm := img.NewVM(BareRunHost(), Limits{})
	if len(vm.GlobalMap) != 8 {
		t.Fatalf("got %d globals", len(vm.GlobalMap))
	}
	vm.GlobalMap[Atom(9999)] = NumValue(42)
	if _, exists := img.GlobalMap[Atom(9999)]; exists {
		t.Fatal("mutating VM GlobalMap mutated BootImage")
	}

	emptyImg := &BootImage{Atoms: NewStrings()}
	emptyVM := emptyImg.NewVM(BareRunHost(), Limits{})
	if emptyVM.GlobalMap == nil {
		t.Fatal("expected non-nil GlobalMap for empty BootImage")
	}
}
