package cmd

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

// R-378-7 §1: the harness adds a minimal dump beside the expanded and the
// planned one. A run's files are its planned, expanded and minimal requests,
// its producer rows and its measurements, and the minimal file is the
// request in its smallest registered form as the run measured it.
func TestReplayGateRunWritesTheMinimalDumpBesideThePlannedAndExpandedOnes(t *testing.T) {
	dir := t.TempDir()
	dump := func(text string) replayRequestDump {
		return replayRequestDump{Messages: []llm.Message{{Role: "user", Content: text}}}
	}
	run := replayGateRun{Run: 1, VariantKey: "0123456789abcdef", MaskedSHA256: "0", MaskedSortedSHA256: "1"}
	run.planned, run.expanded, run.minimal = dump("planned"), dump("expanded"), dump("minimal")
	if err := replayGateWriteRun(dir, run, nil); err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]replayRequestDump{"planned": run.planned, "expanded": run.expanded, "minimal": run.minimal} {
		body, err := os.ReadFile(replayGateRunFile(dir, 1, kind))
		if err != nil {
			t.Fatalf("the run has no %s dump: %v", kind, err)
		}
		var got replayRequestDump
		if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("the %s dump is not the run's %s request: %s (%v)", kind, kind, body, err)
		}
	}
}
