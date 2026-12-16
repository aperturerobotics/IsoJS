package json

import (
	"fmt"
	"strings"
	"testing"
)

// TestTextBufMatchesBuilder writes the same strings, bytes and formatted
// text to a textBuf and a strings.Builder across many growths and checks the
// text matches, including text taken before later writes.
func TestTextBufMatchesBuilder(t *testing.T) {
	var got textBuf
	var want strings.Builder
	var early string
	for i := range 3000 {
		switch i % 3 {
		case 0:
			s := strings.Repeat("x", i%70)
			got.WriteString(s)
			want.WriteString(s)
		case 1:
			_ = got.WriteByte(byte('a' + i%26))
			want.WriteByte(byte('a' + i%26))
		default:
			fmt.Fprintf(&got, `\u%04x`, i)
			fmt.Fprintf(&want, `\u%04x`, i)
		}
		if i == 100 {
			early = got.String()
		}
	}
	if got.String() != want.String() || got.Len() != want.Len() {
		t.Fatalf("text differs: %d bytes, want %d", got.Len(), want.Len())
	}
	if !strings.HasPrefix(want.String(), early) || len(early) == 0 {
		t.Fatalf("text taken early changed")
	}
}
