package tracequery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestRenderMechanismsRequirePhysicalStageEvidence(t *testing.T) {
	android, err := os.ReadFile("testdata/render_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	base, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	ohStage := func(outer, inner string) string {
		trace := strings.Replace(string(base), "AppImage:Updating", outer, 1)
		return strings.Replace(trace, "AppImage:Updating", inner, 1)
	}
	for _, tc := range []struct {
		name, trace, token string
		pid                int
		start, end, want   float64
	}{
		{"AOSP UI Sleep", string(android), types.TraceAOSPRenderWait, 7, 1, 1.010, 3},
		{"AOSP RenderThread Running", string(android), types.TraceAOSPRenderState, 17, 1.003, 1.012, 2.5},
		{"guest marker namespace", strings.ReplaceAll(string(android), "|7", "|500"), types.TraceAOSPRenderWait, 7, 1, 1.010, 3},
		{"wrong vsync", strings.Replace(string(android), "DrawFrames 9", "DrawFrames 10", 1), types.TraceAOSPRenderWait, 7, 1, 1.010, 0},
		{"other process RenderThread", strings.ReplaceAll(string(android), "render-17 (7)", "render-17 (17)"), types.TraceAOSPRenderState, 17, 1.003, 1.012, 0},
		{"layout with HiTrace envelope", ohStage("H:UITaskScheduler::FlushTask|M0538", "H:[1,2,0]#FlushLayoutTask|M0538|args=x"), types.TraceOHUILayout, 100, 5, 5.020, 2},
		{"render update under scheduler", ohStage("H:UITaskScheduler::FlushTask", "H:FlushRenderTask"), types.TraceOHUIRenderTask, 100, 5, 5.020, 2},
		{"layout measure alias", ohStage("H:UIVsyncTask[id:9]", "H:CreateTaskMeasure"), types.TraceOHUILayout, 100, 5, 5.020, 2},
		{"FrameNode render alias", ohStage("H:UIVsyncTask[id:9]", "H:FrameNode[Text]::RenderTask"), types.TraceOHUIRenderTask, 100, 5, 5.020, 2},
		{"RS divided command alias", ohStage("H:RSMainThread::ProcessCommand", "H:OtherWork"), types.TraceOHRSCommand, 100, 5, 5.020, 7},
		{"layout without scheduler", ohStage("H:OtherScope", "H:FlushLayoutTask"), types.TraceOHUILayout, 100, 5, 5.020, 0},
		{"double HiTrace trailer", ohStage("H:UITaskScheduler::FlushTask", "H:FlushLayoutTask|M0538|C38"), types.TraceOHUILayout, 100, 5, 5.020, 0},
		{"RS command", ohStage("H:RSMainThread::ProcessCommandUni", "H:RSMainThread::ProcessCommandUni"), types.TraceOHRSCommand, 100, 5, 5.020, 9},
		{"RS command lookalike", ohStage("H:RSMainThread::ProcessCommandUniWrapper", "H:OtherScope"), types.TraceOHRSCommand, 100, 5, 5.020, 0},
		{"hardware commit stage", ohStage("H:CommitLayers rate:60", "H:CommitLayers rate:60"), types.TraceOHHardwareCommit, 100, 5, 5.020, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "render.ftrace")
			if err := os.WriteFile(path, []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "frame_root_cause_bundle", PID: tc.pid, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true}
			result := Run(idx, q)
			if result.FrameRootCauseBundle == nil || result.FrameRootCauseBundle.RootCauseRank == nil {
				t.Fatal("missing production rank")
			}
			var found bool
			for _, row := range result.FrameRootCauseBundle.RootCauseRank.Items {
				if row.Type != tc.token {
					continue
				}
				if found || tc.want == 0 || row.Rank <= 0 || row.EffectiveImpactMs != tc.want || row.LineStart <= 0 {
					t.Fatalf("unexpected stage %s rank=%d impact=%g (wanted %g)", row.Type, row.Rank, row.EffectiveImpactMs, tc.want)
				}
				found = true
			}
			if found != (tc.want > 0) {
				t.Fatalf("stage %s found=%v, expected %g ms", tc.token, found, tc.want)
			}
		})
	}
}
