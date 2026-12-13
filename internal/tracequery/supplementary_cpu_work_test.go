package tracequery

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestSupplementaryCPUWorkRanksExclusiveRunning(t *testing.T) {
	base, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, outer, child, token string
		start, end, want          float64
		edit                      func(string) string
	}{
		{"serialization", "java.io.ObjectOutputStream#writeObject", "unrelated child", types.TraceDataSerialize, 5, 5.020, 7, nil},
		{"compression with nested decompression", "zlib::deflate", "BrotliDecoderDecompress", types.TraceCompression, 5, 5.020, 9, nil},
		{"crypto", "Cipher.doFinal", "unrelated child", types.TraceCrypto, 5, 5.020, 7, nil},
		{"sorting", "std::stable_sort", "unrelated child", types.TraceDataSort, 5, 5.020, 7, nil},
		{"ART allocation", "art::gc::Heap::AllocObjectWithAllocator", "unrelated child", types.TraceObjectAllocation, 5, 5.020, 7, nil},
		{"Harmony HiTrace allocation", "H:[1,2,0]#ObjectFactory::NewJSObject|M0538|args=x", "unrelated child", types.TraceObjectAllocation, 5, 5.020, 7, nil},
		{"guest payload PID differs", "cJSON_PrintUnformatted", "unrelated child", types.TraceDataSerialize, 5, 5.020, 7, func(s string) string { return strings.ReplaceAll(s, "|100", "|700") }},
		{"plain inflate is not compression", "inflate", "ZSTD_decompressWrapper", types.TraceCompression, 5, 5.020, 0, nil},
		{"no Running in the clipped marker window", "Arrays.sort", "unrelated child", types.TraceDataSort, 5.006, 5.012, 0, nil},
		{"unclosed stage", "Arrays.sort", "unrelated child", types.TraceDataSort, 5, 5.020, 0, func(s string) string {
			return strings.ReplaceAll(s, "tracing_mark_write: E|100", "tracing_mark_write: I|100|unrelated|M38")
		}},
		{"different physical thread", "Arrays.sort", "unrelated child", types.TraceDataSort, 5, 5.020, 0, func(s string) string {
			return strings.ReplaceAll(s, "app-100 (100) [001] .... 5.002000", "peer-300 (300) [001] .... 5.002000")
		}},
		{"exact frame threshold", "Arrays.sort", "unrelated child", types.TraceDataSort, 5, 5.140, 7, nil},
		{"below frame threshold", "Arrays.sort", "unrelated child", types.TraceDataSort, 5, 5.140020, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.outer, 1)
			trace = strings.Replace(trace, "AppImage:Updating", tc.child, 1)
			if tc.edit != nil {
				trace = tc.edit(trace)
			}
			path := filepath.Join(t.TempDir(), "supplementary.ftrace")
			if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "frame_root_cause_bundle", PID: 100, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true}
			result := Run(idx, q)
			if result.FrameRootCauseBundle == nil || result.FrameRootCauseBundle.RootCauseRank == nil {
				t.Fatal("missing production rank")
			}
			var count int
			for _, row := range result.FrameRootCauseBundle.RootCauseRank.Items {
				if row.Type != tc.token {
					continue
				}
				count++
				if row.Rank <= 0 || row.RunningMs != tc.want || row.EffectiveImpactMs != tc.want ||
					row.SleepMs != 0 || row.RunnableMs != 0 || row.LineStart <= 0 {
					t.Fatalf("%s rank=%d Running=%.6f effective=%.6f, expected %.6f ms", tc.token, row.Rank, row.RunningMs, row.EffectiveImpactMs, tc.want)
				}
			}
			if count > 1 || (count == 1) != (tc.want > 0) {
				t.Fatalf("got %d ranked %s entries for expected %.6f ms", count, tc.token, tc.want)
			}
			if tc.want > 0 {
				account := result.FrameRootCauseBundle.TargetWindowStates
				if account == nil || math.Round(account.DeterministicRunningMs*1e6) != tc.want*1e6 {
					t.Fatalf("exclusive Running did not reach the state account; wanted %.6f ms", tc.want)
				}
			}
		})
	}
}
