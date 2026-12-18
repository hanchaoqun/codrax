package tracediag

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHMC415FrameCatalogPublicScript(t *testing.T) {
	dir := t.TempDir()
	trace, script := filepath.Join(dir, "capture.ftrace"), filepath.Join(dir, "catalog.yaml")
	const data = `app-7 (7) [000] .... 1.000000001: tracing_mark_write: B|7|Choreographer#doFrame 9
app-7 (7) [000] .... 1.003000005: tracing_mark_write: E
app-7 (7) [000] .... 1.004000006: tracing_mark_write: B|7|Choreographer#doFrame 10
app-7 (7) [000] .... 1.005000007: tracing_mark_write: E
other-8 (8) [000] .... 1.006000008: tracing_mark_write: B|8|Choreographer#doFrame 12
other-8 (8) [000] .... 1.007000009: tracing_mark_write: E
app-7 (7) [000] .... 1.008000010: tracing_mark_write: B|7|Choreographer#doFrame 11
`
	if err := os.WriteFile(trace, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{1, 2} {
		input := fmt.Sprintf("version: %d\ndefaults: {pid: 7, window: '1..2'}\nsteps:\n  - {label: frames, view: frame_catalog, max_lines: 2}\n", version)
		if err := os.WriteFile(script, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		failed, err := Run(context.Background(), Options{ScriptPath: script, TracePath: trace}, &out)
		if err != nil || failed != 0 || !strings.Contains(out.String(), "closed_frames=2 unclosed_frames=1 shown=1 omitted=1") ||
			!strings.Contains(out.String(), "frame=f1 vsync=9 tid=7") ||
			!strings.Contains(out.String(), "start_ns=1000000001 end_ns=1003000005 lines=1-2") ||
			strings.Count(out.String(), "vsync=") != 1 {
			t.Errorf("v%d: incorrect frame scope or budget: %v (failed=%d)\n%s", version, err, failed, out.String())
		}
	}
}
