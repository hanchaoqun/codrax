package tracequery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestRuntimeMemoryMechanismsRankMeasuredStates(t *testing.T) {
	base, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	mixed, err := os.ReadFile("testdata/storage_sync.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := func(outer, child string) string {
		s := strings.Replace(string(base), "AppImage:Updating", outer, 1)
		return strings.Replace(s, "AppImage:Updating", child, 1)
	}
	mixedWait := func(outer string) string {
		s := strings.Replace(string(mixed), "libc::fsync", outer, 1)
		return strings.Replace(s, "java.nio.channels.FileChannel.force", "unrelated child", 1)
	}
	for _, tc := range []struct {
		name, trace, token             string
		start, end                     float64
		running, sleep, dState, ioWait float64
	}{
		{"runtime pause counts all waits", mixedWait("StopTheWorld"), types.TraceRuntimePause, 5, 5.020, 0, 2, 2, 3},
		{"ART GC completion counts only Sleep", mixedWait("art::gc::Heap::WaitForGcToCompleteLocked"), types.TraceGCCompletionWait, 5, 5.020, 0, 2, 0, 0},
		{"Harmony GC completion follows frame wait states", mixedWait("H:[1,2,0]#SuspendTime::WaitGCFinished|M0538"), types.TraceGCCompletionWait, 5, 5.020, 0, 2, 2, 3},
		{"GC execution has no completion wait", mixedWait("concurrent copying GC"), types.TraceGCCompletionWait, 5, 5.020, 0, 0, 0, 0},
		{"runtime pause isn't automatically a GC wait", mixedWait("SafepointSynchronize::begin"), types.TraceGCCompletionWait, 5, 5.020, 0, 0, 0, 0},
		{"guest uses physical TID", strings.ReplaceAll(trace("WaitForGC", "unrelated child"), "|100", "|700"), types.TraceGCCompletionWait, 5, 5.020, 0, 5, 0, 0},
		{"page fault excludes unrelated child", trace("handle_mm_fault", "unrelated child"), types.TraceMemoryPageFaultDuration, 5, 5.020, 7, 0, 0, 0},
		{"nested fault measured once", trace("handle_mm_fault", "do_swap_page"), types.TraceMemoryPageFaultDuration, 5, 5.020, 9, 0, 0, 0},
		{"direct reclaim excludes unrelated child", trace("H:try_to_free_pages", "unrelated child"), types.TraceMemoryDirectReclaim, 5, 5.020, 7, 0, 0, 0},
		{"page fault excludes all waits", mixedWait("major_page_fault"), types.TraceMemoryPageFaultDuration, 5, 5.020, 4, 0, 0, 0},
		{"wait-only clip cannot yield reclaim CPU", trace("try_to_free_pages", "unrelated child"), types.TraceMemoryDirectReclaim, 5.006, 5.012, 0, 0, 0, 0},
		{"unclosed runtime pause", strings.ReplaceAll(trace("SuspendAll", "unrelated child"), "tracing_mark_write: E|100", "tracing_mark_write: I|100|unrelated|M38"), types.TraceRuntimePause, 5, 5.020, 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "runtime-memory.ftrace")
			if err := os.WriteFile(path, []byte(tc.trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "frame_root_cause_bundle", PID: 100, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true}
			bundle := Run(idx, q).FrameRootCauseBundle
			if bundle == nil || bundle.RootCauseRank == nil {
				t.Fatal("missing production rank")
			}
			want := tc.running + tc.sleep + tc.dState + tc.ioWait
			var found bool
			for _, row := range bundle.RootCauseRank.Items {
				if row.Type != tc.token {
					continue
				}
				if found || want == 0 || row.Rank <= 0 || row.EffectiveImpactMs != want || row.LineStart <= 0 ||
					row.RunningMs != tc.running || row.SleepMs != tc.sleep || row.DStateMs != tc.dState || row.IOWaitMs != tc.ioWait || row.RunnableMs != 0 {
					t.Fatalf("unexpected %s rank=%d impact=%.6f states=%.6f/%.6f/%.6f/%.6f, want %.6f", row.Type, row.Rank,
						row.EffectiveImpactMs, row.RunningMs, row.SleepMs, row.DStateMs, row.IOWaitMs, want)
				}
				found = true
			}
			if found != (want > 0) {
				t.Fatalf("%s found=%v, want %.6f ms", tc.token, found, want)
			}
		})
	}
}
