package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC419PublicIOEndpointAuthority(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": 1, "time_end": 1.01})
	const rq, bio = "RQ: 9 starts, 7 completions", "BIO: 1 start, 0 completions"
	check := func(surface, text string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: missing %q", surface, w)
			}
		}
	}
	check("query", result.Summary, "block_complete=9", "retrieval inventory", rq, bio)
	var coverage, pairing string
	for _, r := range result.Observations {
		switch r.Predicate {
		case "io_activity_coverage":
			coverage = r.Summary
		case "io_inflight_coverage":
			pairing += r.Summary
		}
	}
	check("observations", coverage, "all devices", "supported_endpoints=17", rq, bio)
	check("ambiguity", pairing, "ambiguous_cohorts=1", "pairing_suppressed=2", "starts, not cohorts")
	seen := 0
	view := types.BuildAnswerSemanticViewForBusContext(bus)
	for _, table := range view.RuntimeMeasurementContract.Choices() {
		if !strings.Contains(table.ObservationID, "#io_activity:") || table.View != types.RuntimeMeasurementSummary {
			continue
		}
		want, other := rq, bio
		if strings.HasPrefix(table.Label, "BIO ") {
			want, other = other, want
		}
		notes := strings.Join(table.Notes, "\n")
		check(table.Label, notes, want, "all devices")
		if strings.Contains(notes, other) {
			t.Error("other endpoint family imported into group notes")
		}
		seen++
	}
	if seen != 5 {
		t.Fatalf("missing endpoint tables: %d", seen)
	}
}
