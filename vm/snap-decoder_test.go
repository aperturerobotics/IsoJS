package vm

import "testing"

// TestSnapDecoderLegacyBig checks that a host-created BigInt saved as decimal
// text decodes inline when it fits in 31 bits, and otherwise as a heap BigInt
// whose id follows the snapshot's objects, in decode order.
func TestSnapDecoderLegacyBig(t *testing.T) {
	dec := snapDecoder{next: 5}
	small := dec.val(snapValue{Kind: KindBig, Big: "-12"})
	if n, ok := InlineBig(small.Obj()); !ok || n != -12 {
		t.Fatalf("small legacy BigInt must decode inline: %+v", small)
	}
	huge := dec.val(snapValue{Kind: KindBig, Big: "123456789012345678901234567890"})
	edge := dec.val(snapValue{Kind: KindBig, Big: "1073741824"})
	if huge.Obj() != 5 || edge.Obj() != 6 || len(dec.bigs) != 2 {
		t.Fatalf("large legacy BigInts must take ids after the objects: %+v %+v", huge, edge)
	}
	if dec.bigs[0].String() != "123456789012345678901234567890" || dec.bigs[1].String() != "1073741824" {
		t.Fatalf("appended values wrong: %v", dec.bigs)
	}
	if obj := dec.val(snapValue{Kind: KindObj, Obj: 3}); obj.Obj() != 3 || dec.next != 7 {
		t.Fatal("values without BigInt text decode as stored")
	}
}
