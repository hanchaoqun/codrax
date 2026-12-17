package tracequery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHarmonyFineRenderRank(t *testing.T) {
	raw, err := os.ReadFile("testdata/harmony_fine_render.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := string(raw)
	for _, tc := range []struct {
		name, trace string
		tid         int
		start, end  float64
		want        map[string]float64
	}{
		{"ArkUI physical thread", trace, 100, 5, 5.020, map[string]float64{
			types.TraceOHUIBuild: 5, types.TraceOHUIAnimation: 4, types.TraceOHCustomBuild: 2,
		}},
		{"Render Service physical thread", trace, 300, 5, 5.020, map[string]float64{
			types.TraceOHRSAnimation: 2, types.TraceOHRSOcclusion: 2, types.TraceOHRSPrepare: 4,
		}},
		{"Render Service worker thread", trace, 301, 5, 5.020, map[string]float64{types.TraceOHRSDraw: 4.5, types.TraceOHRSSkip: 2}},
		{"Android guest stays separate in a mixed capture", strings.ReplaceAll(trace, "B|100|H:", "B|100|"), 100, 5, 5.020, nil},
		{"Android render point names do not become RS stages", strings.ReplaceAll(trace, "|H:", "|"), 300, 5, 5.020, nil},
		{"non-drawing skip never becomes a drawing candidate", strings.ReplaceAll(strings.ReplaceAll(trace, "Render vsyncId:", "RenderFrame vsyncId:"), "OnDraw[app]", "OnDraw[app] SkipDraw"), 301, 5, 5.020, map[string]float64{types.TraceOHRSSkip: 4.5}},
		{"only exact UI names", strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(trace, "Build[Example]", "BuildHelper[Example]"), "CustomNode:BuildItem", "CustomNode:BuildItemWrapper"), "FlushAnimationClosure", "FlushAnimationClosureWrapper"), 100, 5, 5.020, nil},
		{"unrelated UI role cannot claim RS Animate", strings.ReplaceAll(trace, "FlushAnimationClosure", "Animate [nodeSize, totalAnimationSize] is [1, 2]"), 100, 5, 5.020, map[string]float64{types.TraceOHUIBuild: 5, types.TraceOHCustomBuild: 2}},
		{"Hitrace chain envelope", strings.ReplaceAll(trace, "H:FlushAnimationClosure", "H:[1,2,0]#FlushAnimationClosure|M0538"), 100, 5, 5.020, map[string]float64{types.TraceOHUIBuild: 5, types.TraceOHUIAnimation: 4, types.TraceOHCustomBuild: 2}},
		{"waiting and Runnable inside animation", trace, 100, 5.011, 5.014, nil},
		{"incomplete window excludes clipped stage", trace, 100, 5.012, 5.020, nil},
		{"partially unknown scheduler", strings.ReplaceAll(trace, "next_comm=app next_pid=100 next_prio=120", "next_comm=other next_pid=999 next_prio=120"), 100, 5, 5.020, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "harmony.ftrace")
			if err := os.WriteFile(path, []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "root_cause_rank", PID: tc.tid, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true}
			rank := BuildRootCauseRank(idx, q)
			found := make(map[string]bool)
			for _, row := range rank.Items {
				if !isHarmonyFineRenderStage(row.Type) {
					continue
				}
				if found[row.Type] || tc.want[row.Type] == 0 || row.Rank <= 0 || row.EffectiveImpactMs != tc.want[row.Type] || row.LineStart <= 0 {
					t.Fatalf("unexpected stage %s rank=%d impact=%g (wanted %g)", row.Type, row.Rank, row.EffectiveImpactMs, tc.want[row.Type])
				}
				found[row.Type] = true
			}
			if len(found) != len(tc.want) {
				t.Fatalf("found stages %v, expected %v, rank %+v", found, tc.want, rank.Items)
			}
		})
	}
}

func isHarmonyFineRenderStage(token string) bool {
	for _, stage := range harmonyFineRenderStages {
		if stage == token {
			return true
		}
	}
	return false
}
