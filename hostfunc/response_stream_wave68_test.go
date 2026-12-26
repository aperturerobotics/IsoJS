package hostfunc

import "testing"

func BenchmarkDecodeBodyBOM(b *testing.B) {
	body := append([]byte{0xEF, 0xBB, 0xBF}, []byte("{\"status\":\"ok\",\"items\":[1,2,3,4,5]}")...)
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		sink = decodeBody(body)
	}
	_ = sink
}

func TestDecodeBodyBOMCases(t *testing.T) {
	cases := []struct {
		in   []byte
		want string
	}{
		{nil, ""},
		{[]byte{0xEF, 0xBB, 0xBF}, ""},
		{[]byte{0xEF, 0xBB, 0xBF, 'h', 'i'}, "hi"},
		{[]byte("plain"), "plain"},
		{[]byte{0xEF, 0xBB, 0xBF, 0xFF, 'a'}, "\ufffda"},
	}
	for _, tc := range cases {
		if got := decodeBody(tc.in); got != tc.want {
			t.Fatalf("decodeBody(%x) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
