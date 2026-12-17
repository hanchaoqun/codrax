package tracequery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestAOSPApplicationMechanismsUsePhysicalMeasuredStates(t *testing.T) {
	raw, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	fixture := func(marker, outer, thread string) string {
		trace := strings.Replace(string(raw), "AppImage:Updating", marker, 1)
		trace = strings.Replace(trace, "AppImage:Updating", "unclassified nested work", 1)
		if outer != "" {
			first := "        app-100 (100) [001] .... 5.002000:"
			last := "        app-100 (100) [001] .... 5.019000:"
			trace = strings.Replace(trace, first, fmt.Sprintf("        app-100 (100) [001] .... 5.001000: tracing_mark_write: B|100|%s\n", outer)+first, 1)
			trace = strings.Replace(trace, last, "        app-100 (100) [001] .... 5.018000: tracing_mark_write: E|100\n"+last, 1)
		}
		trace = strings.ReplaceAll(trace, "app-100", thread+"-100")
		return strings.ReplaceAll(trace, "comm=app", "comm="+thread)
	}
	for _, tc := range []struct {
		name, token, trace string
		want               float64
	}{
		{"proxy CPU excludes nested work and all nonrunning states", types.TraceGraphicsReadbackCPU, fixture("RenderProxy#copyImageInto readback", "Choreographer#doFrame 44", "app"), 7},
		{"proxy waits count Sleep only in this fixture", types.TraceGraphicsReadbackWait, fixture("RenderProxy#copyImageInto readback", "Choreographer#doFrame 44", "app"), 5},
		{"RenderThread readback", types.TraceGraphicsReadbackCPU, fixture("copySurfaceInto", "DrawFrames 44", "RenderThread"), 7},
		{"no nonproxy readback on UI thread", types.TraceGraphicsReadbackCPU, fixture("copySurfaceInto", "Choreographer#doFrame 44", "app"), 0},
		{"nested source buffer fence", types.TraceGraphicsReadbackFenceWait, fixture("sync_wait", "copySurfaceInto", "RenderThread"), 5},
		{"no unrelated renderer fence", types.TraceGraphicsReadbackFenceWait, fixture("sync_wait", "draw work", "RenderThread"), 0},
		{"no fence on application thread", types.TraceGraphicsReadbackFenceWait, fixture("sync_wait", "copySurfaceInto", "app"), 0},
		{"GPU forced completion", types.TraceGPUCompletionWait, fixture("Finishing GPU work", "DrawFrames 44", "RenderThread"), 5},
		{"no GPU conclusion for a lookalike", types.TraceGPUCompletionWait, fixture("Finishing GPU work now", "DrawFrames 44", "RenderThread"), 0},
		{"no GPU conclusion on app thread", types.TraceGPUCompletionWait, fixture("Finishing GPU work", "Choreographer#doFrame 44", "app"), 0},
		{"complete Android input identity", types.TraceInputHandler, fixture("deliverInputEvent src=0x1002 eventTimeNano=1000 id=0x6", "Choreographer#doFrame 44", "app"), 7},
		{"incomplete Android input identity", types.TraceInputHandler, fixture("deliverInputEvent src=0x1002 eventTimeNano=1000", "Choreographer#doFrame 44", "app"), 0},
		{"asynchronous input activity is not a call", types.TraceInputHandler, strings.ReplaceAll(strings.ReplaceAll(fixture("deliverInputEvent src=0x1002 eventTimeNano=1000 id=0x6", "Choreographer#doFrame 44", "app"), "B|100|deliverInputEvent src=0x1002 eventTimeNano=1000 id=0x6", "S|100|deliverInputEvent src=0x1002 eventTimeNano=1000 id=0x6|9"), "5.017000: tracing_mark_write: E|100", "5.017000: tracing_mark_write: F|100|deliverInputEvent src=0x1002 eventTimeNano=1000 id=0x6|9"), 0},
		{"renderer context names do not accept a substring", types.TraceGraphicsContextCreation, fixture("before Creating EGLContext", "DrawFrames 44", "RenderThread"), 0},
		{"native Harmony capture without Android side", types.TraceTextLayout, fixture("H:Constructing StaticLayout", "H:UIVsyncTask", "app"), 0},
		{"Android guest payload namespace is not scheduler TID", types.TraceTextLayout, strings.ReplaceAll(fixture("H:Constructing StaticLayout|M0538", "H:Choreographer#doFrame 44", "app"), "|100|", "|9100|"), 7},
		{"image encode exact named codec", types.TraceImageEncode, fixture("H:SkPngEncoder::Encode", "H:UIVsyncTask", "app"), 7},
		{"image decode is not encode", types.TraceImageEncode, fixture("ImageDecoder_nDecodeBitmap", "Choreographer#doFrame 44", "app"), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "work.ftrace")
			if err := os.WriteFile(path, []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "frame_root_cause_bundle", PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true}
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

func TestAOSPRepeatedTraversalRequiresOneFrameAndIndependentCallbacks(t *testing.T) {
	makeCall := func(name string, start, end int) TraceSpanSummary {
		return TraceSpanSummary{Name: name, Thread: ThreadRef{PID: 10}, StartTs: float64(start), EndTs: float64(end), StartLine: start, EndLine: end}
	}
	first := makeCall("Choreographer#doFrame 1", 1, 20)
	second := makeCall("Choreographer#doFrame 2", 21, 40)
	call := makeCall("traversal", 3, 9)
	for _, tc := range []struct {
		name  string
		marks []TraceSpanSummary
		want  int
	}{
		{"independent callbacks on one frame", []TraceSpanSummary{call, makeCall("traversal", 11, 19)}, 2},
		{"two different frames are not repetition", []TraceSpanSummary{call, makeCall("traversal", 23, 29)}, 0},
		{"nested callbacks are not repetition", []TraceSpanSummary{call, makeCall("traversal", 4, 8)}, 0},
		{"nested measure and layout are not callbacks", []TraceSpanSummary{call, makeCall("performMeasure", 4, 5), makeCall("performLayout", 6, 8)}, 0},
		{"layout trigger precedes work", []TraceSpanSummary{makeCall("requestLayout", 2, 3), makeCall("performTraversals", 5, 19), makeCall("performMeasure", 6, 7)}, 2},
		{"a later trigger does not explain earlier traversal", []TraceSpanSummary{call, makeCall("requestLayout", 10, 11)}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(aospRepeatedTraversalMarkers(tc.marks, []TraceSpanSummary{first, second})); got != tc.want {
				t.Fatalf("got %d callbacks or layout points, want %d", got, tc.want)
			}
		})
	}
}

func TestAOSPApplicationMechanismsFollowVerifiedRenderParticipant(t *testing.T) {
	raw, err := os.ReadFile("testdata/render_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := strings.ReplaceAll(string(raw), "syncFrameState", "Creating EGLContext")
	for _, tc := range []struct {
		name, trace string
		want        bool
	}{
		{"same process and VSync", trace, true},
		{"different VSync", strings.ReplaceAll(trace, "DrawFrames 9", "DrawFrames 10"), false},
		{"different process", strings.ReplaceAll(trace, "render-17 (7)", "render-17 (17)"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "joint.ftrace")
			if err := os.WriteFile(path, []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "frame_root_cause_bundle", PID: 7, TimeStart: 1, TimeEnd: 1.010, TimeStartSet: true, TimeEndSet: true}
			frame := MeasureFrameJointAnalysis(idx, q, Run(idx, q), nil)
			found := false
			if frame != nil {
				for _, candidate := range frame.Candidates {
					if candidate.Mechanism != types.TraceGraphicsContextCreation {
						continue
					}
					if candidate.Participant != "render" || candidate.TID != 17 || candidate.Admission != "admitted" || candidate.ImpactNS != 2_500_000 {
						t.Fatalf("incorrect renderer evidence: %+v", candidate)
					}
					found = true
				}
			}
			if found != tc.want {
				t.Fatalf("renderer conclusion found=%t, want %t", found, tc.want)
			}
		})
	}
}
