package tool

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414PublicInFlightPreviewKeepsUnequalWriteSpans(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	_, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": 1, "time_end": 1.010})
	for _, row := range result.Observations {
		if row.Predicate != "io_inflight" || !slices.Contains(row.RichNotes,
			types.TraceNoteKeyIOInFlightGroup+"=layer=block endpoint_family=block_rq dev=8,0 op=W all_issuers") {
			continue
		}
		// The middle gap remains in the complete timeline. Keeping both actual
		// writes takes no more space than retaining the gap and the first write.
		const want = types.TraceNoteKeyIOInFlightTimeline + "=seconds:requests; omitted=1; sample_rows0=0,1,3,4; " +
			"[1.000000,1.001000):0;[1.001000,1.003000):1;[1.005000,1.009000):1;[1.009000,1.010000):0"
		selected := []types.ObservationRecord{row}
		compact := types.ProjectObservationPromptRecords(selected, nil, nil, types.SemanticReviewObservationPromptProjectionOptions(1))
		if len(compact) != 1 || !slices.Contains(compact[0].Notes, want) || !slices.Contains(row.RichNotes, want) {
			t.Fatalf("missing write interval at public handoff: %+v", compact)
		}
		if !strings.Contains(result.Summary, "[1.003000,1.005000) seconds: 0 requests") ||
			!strings.Contains(compact[0].Summary, "request_ms=6 request·ms") {
			t.Fatal("compact preview replaced the complete native account")
		}
		projection := types.CompileTraceCausalProjection(types.ObservationLedger{Records: selected})
		if projection.PrimaryRootCause != nil || len(projection.OnChainCauses)+len(projection.RankedSeats) != 0 {
			t.Fatal("in-flight sample is not evidence of a wait or root cause")
		}
		return
	}
	t.Fatal("missing native write group")
}

func TestHMC414SchedulerPreviewSelectsByNativeContribution(t *testing.T) {
	for _, tc := range []struct {
		name   string
		times  []float64
		depths []int
		want   string
	}{
		{"longer", []float64{1, 2, 3, 4, 6, 7}, []int{0, 1, 0, 1, 0}, "0,3,4"},
		{"deeper", []float64{1, 2, 4, 5, 6, 7}, []int{0, 1, 0, 3, 0}, "0,3,4"},
		{"equal_area_source_order", []float64{1, 2, 3, 4, 5, 6}, []int{0, 2, 0, 2, 0}, "0,1,4"},
		{"skip_over_budget", []float64{1, 2.000000000000001, 3.000000000000001, 4, 5, 6}, []int{0, 9, 0, 1, 0}, "0,3,4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			group := tracequery.SchedulerConcurrencyGroup{OmittedSegments: 8}
			for i, depth := range tc.depths {
				group.Segments = append(group.Segments, tracequery.SchedulerConcurrencySegment{
					StartTs: tc.times[i], EndTs: tc.times[i+1], Threads: depth,
				})
			}
			preview := traceQuerySchedulerConcurrencyTimeline(group)
			assertHMC275CompactCoordinates(t, preview, len(tc.depths), group.OmittedSegments, func(i int) string {
				return fmt.Sprintf("[%s,%s):%d", traceQueryDisplaySeconds(tc.times[i]), traceQueryDisplaySeconds(tc.times[i+1]), tc.depths[i])
			})
			if !strings.Contains(preview, "sample_rows0="+tc.want+";") ||
				len(types.TraceNoteKeySchedulerConcurrencyTimeline+"="+preview) > 160 {
				t.Fatalf("wanted retained rows %s: %s", tc.want, preview)
			}
		})
	}
}
