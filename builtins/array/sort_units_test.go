package array_test

import (
	"slices"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

// TestSortDefaultOrdersLoneSurrogates sorts strings without a comparator
// and checks UTF-16 code unit order where it differs from code point order
// and where a lone surrogate's internal mark would sort as U+10FFFF: a lone
// U+D800 comes before the pair U+D800 U+DC00, which comes before U+E000.
func TestSortDefaultOrdersLoneSurrogates(t *testing.T) {
	v := setupVM()
	lone := vm.EncodeLoneSurrogate(0xD800)
	in := []string{"", "\U00010000", lone, "a"}
	items := make([]vm.Value, len(in))
	for i, s := range in {
		items[i] = v.StrVal(s)
	}
	arr := v.NewArray(items)
	call(t, v, arr, "sort")

	var got []string
	for _, el := range v.Obj(arr.Obj()).Items {
		got = append(got, v.Text(el.Str()))
	}
	if want := []string{"a", lone, "\U00010000", ""}; !slices.Equal(got, want) {
		t.Fatalf("sorted %q, want %q", got, want)
	}
}
