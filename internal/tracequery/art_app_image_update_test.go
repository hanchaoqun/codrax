package tracequery

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestARTAppImageUpdateRunningRank(t *testing.T) {
	trace, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	android := string(trace)
	guest := strings.NewReplacer("tracing_mark_write:", "print:", "B|100|", "B|3247|", "E|100", "E|3247").Replace(android)
	for _, tc := range []struct {
		name, trace string
		flavor      TraceFlavor
		pid         int
		start, end  float64
		wantMS      float64
	}{
		{"Android", android, TraceFlavorAndroidAtrace, 100, 5, 5.020, 9},
		{"Android guest physical TID", guest, TraceFlavorHarmonyHitrace, 100, 5, 5.020, 9},
		{"query clips markers and running", android, TraceFlavorAndroidAtrace, 100, 5.004, 5.014, 4},
		{"other thread marker", android, TraceFlavorAndroidAtrace, 200, 5, 5.020, 0},
		{"guest payload PID is not a thread", guest, TraceFlavorHarmonyHitrace, 3247, 5, 5.020, 0},
		{"native Harmony image marker", strings.ReplaceAll(guest, "AppImage:Updating", "H:AppImage:UpdatingPixels"), TraceFlavorHarmonyHitrace, 100, 5, 5.020, 0},
		{"Android image decode marker", strings.ReplaceAll(android, "AppImage:Updating", "ImageDecoder::decodeBitmap"), TraceFlavorAndroidAtrace, 100, 5, 5.020, 0},
		{"unclosed markers", strings.ReplaceAll(android, " E|100", " C|100|counter|1"), TraceFlavorAndroidAtrace, 100, 5, 5.020, 0},
		{"missing scheduler coverage", strings.ReplaceAll(android, "sched_switch:", "untracked_event:"), TraceFlavorAndroidAtrace, 100, 5, 5.020, 0},
		{"waiting only", android, TraceFlavorAndroidAtrace, 100, 5.006, 5.011, 0},
		{"at analysis threshold", android, TraceFlavorAndroidAtrace, 100, 5.002, 5.182, 9},
		{"below analysis threshold", android, TraceFlavorAndroidAtrace, 100, 5, 5.200, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "app-image.ftrace", tc.trace)
			q := Query{PID: tc.pid, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true, TraceFlavorHint: tc.flavor, Limit: 12}
			rank := BuildRootCauseRank(idx, q)
			var found []RootCauseRankItem
			for _, item := range rank.Items {
				if item.Type == types.TraceARTAppImageUpdateCPU {
					found = append(found, item)
				}
			}
			if tc.wantMS == 0 {
				if len(found) != 0 {
					t.Fatalf("unexpected ART rank row: %+v", found)
				}
				return
			}
			if len(found) != 1 {
				t.Fatalf("expected one ART rank row, got %+v from %+v", found, rank.Items)
			}
			item := found[0]
			if item.Rank <= 0 || item.Thread.PID != tc.pid || item.OnChainBasis != RootCauseOnChainBasisSelfDeterministicSpan ||
				item.RunningMs != tc.wantMS || RootCauseRankItemEffectiveImpactMs(item) != tc.wantMS ||
				item.SpanName != artAppImageUpdatingMarker || len(item.MemberLineRanges) != 2 {
				t.Fatalf("incorrect ART rank, Running amount or B/E references: %+v", item)
			}
			q.View = "window_stats"
			states := Run(idx, q).TargetWindowStates
			if states == nil || states.DeterministicRunningStatus != types.TraceRunningWorkMeasured ||
				math.Abs(states.DeterministicRunningMs-tc.wantMS) > 1e-6 {
				t.Fatalf("thread Running account dropped the matched ART work: %+v", states)
			}
			joint := &types.TraceFrameJointAnalysis{Frame: types.TraceFrameAnchor{TID: tc.pid}, ImpactThresholdNS: 1_000_000,
				DelegatedSleep: []types.ObservationSpan{{StartTs: 5.006, EndTs: 5.011}}}
			candidates := frameJointCandidates(joint, found, nil)
			if len(candidates) != 1 || candidates[0].WaitRelation != "outside_delegated_sleep" {
				t.Fatalf("the gap between measured CPU pieces is not AppImage CPU time: %+v", candidates)
			}
		})
	}
}
