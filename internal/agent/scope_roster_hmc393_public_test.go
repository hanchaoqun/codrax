package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC393PublicIOGroupScope(t *testing.T) {
	path := hmc275IOPath(t)
	ctx, results := hmc275IOContext(t, []string{path, path}, []map[string]any{
		{"time_start": .998, "time_end": 1.012},
		{"time_start": 1.0, "time_end": 1.01},
	})
	var groups [2]types.ObservationRecord
	for i, result := range results {
		for _, r := range result.Observations {
			if r.Predicate == types.RuntimeIOInFlightGroupsPredicate {
				groups[i] = r
			}
		}
	}
	wide, exact := groups[0], groups[1]
	if wide.ID == "" || exact.ID == "" || wide.ID == exact.ID || wide.ClaimKey == exact.ClaimKey {
		t.Fatal("expected distinct public IO roster publications")
	}
	before := string(hmc218CausalProjection(t, ctx))
	prompt := dependencyObservationMessages(t, ctx.ShallowClone())
	// The tool's compact carrier is a list of identities, not a fact
	// panel. Expansion may remain navigable but must not publish values.
	navigation := "- observation=`" + wide.ID + "` @ `capture.systrace` producer=`trace_query` claim=`" + wide.ClaimKey + "`"
	for _, line := range strings.Split(prompt, "\n") {
		if strings.Contains(line, wide.ID) && strings.TrimSpace(line) != navigation {
			t.Errorf("expanded query roster reached the requested-window prompt: %.1010s", line)
		}
	}
	if !strings.Contains(prompt, "- `"+exact.ID+"`: origin=") || !strings.Contains(prompt, `observation_id="`+exact.ID+`" view="distribution"`) {
		t.Error("requested roster not displayed")
	}
	// The fallback is budgeted by location, not by record: the exact
	// query's first witness can be a higher-ranked latency measurement.
	for _, size := range [][2]int{{8, 260}, {16, 320}} {
		found := false
		for _, row := range answerDocumentFallbackEvidenceRows(ctx, size[0], size[1]) {
			if strings.Contains(row.text, wide.ClaimKey) || strings.Contains(row.loc, "tool_call_id=trace_query[0]") {
				t.Errorf("fallback promoted expanded query: %s %s", row.loc, row.text)
			}
			found = found || strings.Contains(row.loc, "tool_call_id=trace_query[1]")
		}
		if !found {
			t.Errorf("exact query lost its fallback evidence: %v", size)
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Error("display changed causal inputs")
	}
}
