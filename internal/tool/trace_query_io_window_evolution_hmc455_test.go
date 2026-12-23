package tool

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func traceQueryDescriptionBeforeGroupWindowEvolution(t *testing.T, description string) string {
	t.Helper()
	const anchor = "issue_count counts admitted starts, not concurrency."
	const delta = " For time-only [start,end), paired_starts_in_window = both_inside + issue_only; all four endpoint cells sum to accepted_pair_count."
	if strings.Count(description, delta) != 1 || !strings.Contains(description, anchor+delta) {
		t.Fatal("expected a single approved IO population clarification")
	}
	prior := strings.Replace(description, anchor+delta, anchor, 1)
	if fmt.Sprintf("%x", sha256.Sum256([]byte(prior))) != "58fdc74d086fde5a19619b9a9090a15ac2e88dcd52e89f34ffb229a2dd02b5c8" {
		t.Fatal("unreviewed change outside the IO population clarification")
	}
	return prior
}

func TestHMC455IOGroupWindowDescriptionOnly(t *testing.T) {
	traceQueryDescriptionBeforeGroupWindowEvolution(t, (&TraceQuery{}).Description())
}
