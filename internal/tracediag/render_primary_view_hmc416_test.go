package tracediag

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC416SelectedViewBeforeDenseWindow(t *testing.T) {
	loads := make([]tracequery.ThreadCPULoadSummary, HardStepMaxLines+1)
	nodes := make([]tracequery.ChainNode, len(loads))
	families := make([]tracequery.BusinessSpanMention, len(loads))
	for i := range loads {
		loads[i].Summary = "background"
		nodes[i].Summary = "dependency"
		families[i].Name = "business marker"
	}
	stats := &tracequery.WindowStats{
		Window:                tracequery.TimeWindow{StartTs: 1, EndTs: 2},
		IOPressureSummary:     &tracequery.IOPressureSummary{DStateMs: 3.859},
		SupplyPressureSummary: &tracequery.SupplyPressureSummary{TopBackgroundThreads: loads},
		IOActivity:            &tracequery.IOActivityStats{Population: "observed_endpoint_events"},
	}
	chain := &tracequery.ChainResult{Nodes: nodes}
	rank := &tracequery.RootCauseRankResult{
		Items:                []tracequery.RootCauseRankItem{{Rank: 1, Summary: "measured cause"}, {Summary: "diagnostic only"}},
		BusinessSpanMentions: &tracequery.BusinessSpanMentionResult{Families: families},
	}
	for _, tc := range []struct {
		result tracequery.Result
		want   string
	}{
		{tracequery.Result{View: "root_cause_rank", RootCauseRank: rank}, "root_cause_rank.items[0]: measured cause"},
		{tracequery.Result{View: "frame_root_cause_bundle", FrameRootCauseBundle: &tracequery.FrameRootCauseBundle{WakeupChain: chain, RootCauseRank: rank}}, "frame_root_cause_bundle.root_cause_rank.items[0]: measured cause"},
		{tracequery.Result{View: "wakeup_chain", WakeupChain: chain}, "wakeup_chain.nodes[0]: dependency"},
		{tracequery.Result{View: "window_stats", RootCauseRank: rank}, "window_stats.supply_pressure_summary.top_background_threads[0]: background"},
		{tracequery.Result{View: "root_cause_rank"}, "window_stats.supply_pressure_summary.top_background_threads[0]: background"},
	} {
		t.Run(tc.result.View, func(t *testing.T) {
			res := &tc.result
			res.WindowStats = stats
			res.TargetScope = "thread"
			before, _ := json.Marshal(res)
			render := func(cap int) stepBody {
				return renderStepBody(&Step{View: res.View, effMaxLines: cap}, stepOutcome{result: res})
			}
			full := render(10000)
			for _, cap := range []int{1, 4, 200, DefaultStepMaxLines, HardStepMaxLines} {
				body := render(cap)
				if len(body.lines) != cap || body.total != full.total || !reflect.DeepEqual(body.lines, full.lines[:cap]) {
					t.Fatalf("cap %d: changed prefix or total", cap)
				}
				if cap >= 200 {
					out := strings.Join(body.lines, "\n")
					for _, token := range []string{tc.want, "target_scope: thread", "d_state=3.859ms io_wait=not_accounted", tracequery.IOActivityDurationBoundary} {
						if !strings.Contains(out, token) {
							t.Errorf("cap %d: lost %q", cap, token)
						}
					}
				}
			}
			var old, scheduled []string
			renderResultDetailWithPolicy(res, func(s string) { old = append(old, s) }, &nonEventDetailPolicy)
			renderNonEventResultDetail(res, func(s string) { scheduled = append(scheduled, s) })
			sort.Strings(old)
			sort.Strings(scheduled)
			after, _ := json.Marshal(res)
			if !bytes.Equal(before, after) || !reflect.DeepEqual(scheduled, old) {
				t.Error("changed native result or full detail population")
			}
		})
	}
}
