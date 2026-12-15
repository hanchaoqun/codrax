package tool

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Same physical source, but three different populations. The selected
// latency cohorts have one pre-window start; one of their pairs finishes
// on the right boundary and another beyond it.
func TestHMC406PublicIOCountScopes(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	bus, _, _ := hmc17NamedPathContext(t)
	result := hmc17NamedQuery(t, bus, map[string]any{"source": "path", "path": path, "view": "window_stats", "time_start": 1.0, "time_end": 1.01})
	stats := hmc17NamedPayload(t, result).WindowStats
	if stats == nil || stats.IOInFlight == nil || stats.IOPressureSummary == nil {
		t.Fatal("missing public IO views")
	}
	check := func(face, text string, wants ...string) {
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", face, want)
			}
		}
	}
	found := false
	for _, g := range stats.IOInFlight.Groups {
		if g.EndpointFamily != "block_rq" || g.Dev != "8,0" || g.Operation != "R" {
			continue
		}
		found = true
		if g.IssueCount != 6 || g.AcceptedPairCount != 4 || g.PairedStartsInWindow == nil || *g.PairedStartsInWindow != 3 {
			t.Fatalf("changed arrival/intersection: %+v", g)
		}
	}
	if !found {
		t.Fatal("missing RQ read group")
	}
	const basis = "count_basis=cohort_starts+orphan_done"
	const origin = "storage_max_origin=block"
	found = false
	for _, s := range stats.StorageLatencyByLayer {
		if s.Event != "block_rq" || s.Dev != "8,0" || s.Operation != "R" {
			continue
		}
		found = true
		if s.Count != 7 || s.PairedCount != 4 || s.RequestLatencyDistribution == nil || s.RequestLatencyDistribution.SampleCount != 4 {
			t.Fatalf("changed latency accounting: %+v", s)
		}
		check("native", s.Summary, basis, "not window starts")
	}
	if !found {
		t.Fatal("missing request latency group")
	}
	check("raw", result.Summary, basis, "not window starts", origin)
	check("index", stats.IOPressureSummary.Summary, origin, "absolute load", "rule out")
	var storage, pressure int
	for _, row := range result.Observations {
		if row.Predicate == "storage_latency_by_layer" && row.Object == "block_rq" && row.Span.LineStart == 3 {
			storage++
			check("typed", row.Summary, basis, "count=7", "paired=4", "not window starts")
			if strings.Count(row.Summary, basis) != 1 {
				t.Error("duplicate producer summary obscured the native count basis")
			}
			for _, opts := range []types.ObservationPromptProjectionOptions{types.DefaultObservationPromptProjectionOptions(1), types.SemanticReviewObservationPromptProjectionOptions(1)} {
				p := types.ProjectObservationPromptRecords([]types.ObservationRecord{row}, nil, nil, opts)
				if len(p) != 1 {
					t.Fatal("latency row dropped")
				}
				check("compact", p[0].Summary+strings.Join(p[0].Notes, " "), basis, "not window starts", "samples=4")
			}
		}
		if strings.Contains(row.ID, "#io_pressure:") {
			pressure++
			check("typed pressure", row.Summary, origin)
			p := types.ProjectObservationPromptRecords([]types.ObservationRecord{row}, nil, nil, types.SemanticReviewObservationPromptProjectionOptions(1))
			if len(p) != 1 {
				t.Fatal("pressure row dropped")
			}
			check("compact pressure", p[0].Summary, origin)
			check("pressure limits", types.FormatObservationValueContexts(row.ValueContext), "absolute load", "rule out")
		}
	}
	if storage == 0 || pressure != 1 {
		t.Fatalf("storage=%d pressure=%d", storage, pressure)
	}
}
