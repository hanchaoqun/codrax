package tracequery

import (
	"slices"
	"testing"
)

func TestHMC415PIDTailReusesHeaderIndexes(t *testing.T) {
	// Tail matches use byte offsets relative to the final -PID. The
	// full-header grammar remains the reference for unambiguous records.
	for _, line := range []string{
		"  应用-io-9-230 (  99) [001] .... 1.000050: f2fs_write_begin: dev = 8,0",
		"worker-21 [000] .... 200: sched_wakeup: comm=x pid=8",
		"\tworker-31 (-----) [031] d..2 12.01: tracing_mark_write: ",
	} {
		want := ftraceLineRE.FindStringSubmatchIndex(line)
		if got := matchFtraceLineIndex(line); len(want) != 16 || !slices.Equal(got, want) {
			t.Fatalf("header indexes drifted for %q: got %v want %v", line, got, want)
		}
	}
}
