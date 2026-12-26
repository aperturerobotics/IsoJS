package std

import (
	"os"
	"testing"
)

func BenchmarkStdConvertAndError(b *testing.B) {
	se := &StdError{Message: "unexpected EOF"}
	b.ReportAllocs()
	b.ResetTimer()
	var sink string
	for i := 0; i < b.N; i++ {
		_ = ioError(os.ErrNotExist, "readFile")
		sink = se.Error()
	}
	_ = sink
}
