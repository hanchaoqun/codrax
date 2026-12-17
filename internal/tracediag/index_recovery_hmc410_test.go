package tracediag

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

// The same explicit window must be usable on either side of the byte
// threshold. The out-of-window prefix alone exhausts the full index.
func TestHMC410DenseWindowPublicRun(t *testing.T) {
	script, trace, _ := writeRunFixtures(t, `
version: 1
defaults: { window: "1.0..1.6" }
steps:
  - { label: stats, view: window_stats, pid: 20 }
  - { label: rank, view: root_cause_rank, pid: 20 }
`)
	data := strings.Repeat("noise-9 (9) [001] .... 0.100000: cpu_frequency: state=1000000 cpu_id=1\n", 250001) + runTestTrace
	if err := os.WriteFile(trace, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	failed, err := Run(context.Background(), Options{ScriptPath: script, TracePath: trace, Now: fixedNow}, &buf)
	if err != nil || failed != 0 {
		t.Fatalf("Run: %d failed, %v\n%s", failed, err, buf.String())
	}
	for _, want := range []string{"window=1.0..1.6", "window_stats.state_churn[0]", "明细 root_cause_rank:", "结论: 全部 2 步骤成功。"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q\n%s", want, buf.String())
		}
	}
}
