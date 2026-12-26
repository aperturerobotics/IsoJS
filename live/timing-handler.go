package live

import (
	"io"
	"os"
	"time"
)

// TimingHandler records the arrival timestamp of each batch of posted messages.
type TimingHandler struct {
	posts  chan time.Time
	now    func() time.Time
	errOut io.Writer
}

// NewTimingHandler creates a TimingHandler and its timestamp receive channel.
func NewTimingHandler(bufferSize int, now func() time.Time, errOut io.Writer) (*TimingHandler, <-chan time.Time) {
	// Normalize optional defaults so callers can pass zero values safely.
	if bufferSize < 1 {
		bufferSize = 1
	}
	if now == nil {
		now = time.Now
	}
	if errOut == nil {
		errOut = os.Stderr
	}

	// Allocate the buffered timestamp channel shared with the benchmark loop.
	ch := make(chan time.Time, bufferSize)
	return &TimingHandler{
		posts:  ch,
		now:    now,
		errOut: errOut,
	}, ch
}

// OnPostsBytes ignores raw binary post batches.
func (h *TimingHandler) OnPostsBytes(_ [][]byte) {}

// OnPosts records the current timestamp when a JSON post batch arrives.
func (h *TimingHandler) OnPosts(_ []string) {
	select {
	case h.posts <- h.now():
	default:
	}
}

// OnWarning writes runtime warnings to the configured error writer.
func (h *TimingHandler) OnWarning(message string) {
	_, _ = io.WriteString(h.errOut, "warning: "+message+"\n")
}

// OnGpuCanvas ignores GPU canvas updates.
func (h *TimingHandler) OnGpuCanvas(_ *string, _ GpuCanvasState) {}

// OnExit logs unexpected exit statuses to the configured error writer.
func (h *TimingHandler) OnExit(exit LiveExit) {
	if exit.Kind != LiveExitStopped {
		_, _ = io.WriteString(h.errOut, "exit: "+exit.String()+"\n")
	}
}
