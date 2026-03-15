package output

import (
	"fmt"
	"io"
	"time"
)

// LiveWriter writes updating progress lines to a writer.
type LiveWriter struct {
	w     io.Writer
	isTTY bool
}

// NewLiveWriter creates a live progress writer.
// When isTTY is false, no output is produced (piped mode).
func NewLiveWriter(w io.Writer, isTTY bool) *LiveWriter {
	return &LiveWriter{w: w, isTTY: isTTY}
}

// Update writes a single progress line, overwriting the previous one.
func (lw *LiveWriter) Update(elapsed time.Duration, requests int64, rps float64, errors int64, p99Us int64) {
	if !lw.isTTY {
		return
	}
	fmt.Fprintf(lw.w, "\relapsed=%s requests=%d rps=%.1f errors=%d p99=%s",
		elapsed.Round(time.Second),
		requests,
		rps,
		errors,
		formatProgressLatency(p99Us),
	)
}

// Clear removes the progress line.
func (lw *LiveWriter) Clear() {
	if !lw.isTTY {
		return
	}
	fmt.Fprint(lw.w, "\r\033[K")
}

func formatProgressLatency(us int64) string {
	if us < 1000 {
		return fmt.Sprintf("%dμs", us)
	}
	return fmt.Sprintf("%.1fms", float64(us)/1000.0)
}
