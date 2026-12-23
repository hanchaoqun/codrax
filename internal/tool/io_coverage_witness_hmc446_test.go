package tool

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC446PublicIOFullWindowWitnesses(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	var many strings.Builder
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&many, "reader-40 (40) [001] .... 1.000000: block_rq_issue: 8,%d R 4096 () 1000 + 8 [reader]\n", i)
	}
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&many, "irq-80 (2) [001] .... 1.010000: block_rq_complete: 8,%d R () 1000 + 8 [0]\n", i)
	}
	for _, tc := range []struct{ name, input, want string }{
		{"distinct layers", string(body), "第 1 行 block/block_rq 8,0 R、第 2 行 block/block_bio 8,0 R 的配对在途区间覆盖全窗"},
		{"limited details", many.String(), "仅看保留的明细，第 1、2、3、4、5、6、7、8 行的配对在途区间覆盖全窗"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus, result, _ := ioActivityPublicQuery(t, tc.input, map[string]any{"time_start": 1, "time_end": 1.01})
			check := func(text string) {
				t.Helper()
				if !strings.Contains(text, tc.want+"，其他组的空档不是全局空档。") {
					t.Errorf("wrong full-window details: %.200s", text)
				}
			}
			seen := 0
			for _, obs := range result.Observations {
				if obs.Predicate == types.RuntimeIOInFlightGroupsPredicate {
					check(obs.Summary)
					seen++
				}
			}
			for _, table := range types.BuildAnswerSemanticViewForBusContext(bus).RuntimeMeasurementContract.Choices() {
				if table.Grouping != nil && strings.HasSuffix(table.ObservationID, "#"+types.RuntimeIOInFlightGroupsPredicate) {
					check(strings.Join(table.Notes, " "))
					seen++
				}
			}
			if seen != 3 {
				t.Fatalf("got %d surfaces, want summary, roster and distribution", seen)
			}
		})
	}
}

func TestHMC446IOCoverageOnlyValidatedDetails(t *testing.T) {
	g := tracequery.IOInFlightGroup{
		SourcePath: "a", Layer: "block", EndpointFamily: "block_rq", Dev: "8,0", Operation: "R",
		AcceptedPairCount: 1, IssueCount: 1, EndpointWindowCounts: &tracequery.IOInFlightEndpointWindowCounts{IssueOnly: 1},
		DepthDuration: &tracequery.IntervalDepthDuration{WindowMs: 1000, PeakDepth: 1},
		Values:        &tracequery.IOInFlightValues{PeakRequests: 1, BusyMs: 1000},
	}
	s := &tracequery.IOInFlightStats{Window: &tracequery.IOInFlightWindow{StartTs: 0, EndTs: 1}, GroupCount: 5,
		Groups: []tracequery.IOInFlightGroup{g, g, g, g, g}}
	s.Groups[1].SourcePath = "b"
	s.Groups[2].EndpointWindowCounts = nil
	s.Groups[3].DepthDuration = &tracequery.IntervalDepthDuration{WindowMs: 1000, PeakDepth: 1, ZeroContributionMs: 0.000001}
	s.Groups[4].Operation = strings.Repeat("W", 500)
	if got := ioCoverageWitness(s, "a"); !strings.HasPrefix(got, "第 1、5 行的配对在途区间覆盖全窗") || len(got) > 160 {
		t.Fatal("lost row addresses, expanded coverage or exceeded budget:", got)
	}
}
