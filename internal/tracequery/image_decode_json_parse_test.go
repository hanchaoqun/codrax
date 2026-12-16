package tracequery

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestImageDecodeAndJSONParseMeasuredRunning(t *testing.T) {
	fixture, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, outer, inner, token string
		flavor                    TraceFlavor
		pid                       int
		ms                        float64
	}{
		{"Android decode", "ImageDecoder_nDecodeBitmap", "Decoding 512x256 bitmap", types.TraceImageDecode, TraceFlavorAndroidAtrace, 100, 9},
		{"guest decode", "ImageDecoder_nDecodeBitmap", "Decoding 512x256 bitmap", types.TraceImageDecode, TraceFlavorHarmonyHitrace, 100, 9},
		{"Harmony decode", "H:ImageSource::DecodeImage", "DoDecodeWork", types.TraceImageDecode, TraceFlavorHarmonyHitrace, 100, 9},
		{"Android JSON excludes other child", "JSON.parse", "child work", types.TraceJSONParse, TraceFlavorAndroidAtrace, 100, 7},
		{"guest JSON deduplicates parser child", "JSON.parse", "cJSON_Parse", types.TraceJSONParse, TraceFlavorHarmonyHitrace, 100, 9},
		{"Harmony JSON", "H:JSON::Parse", "child work", types.TraceJSONParse, TraceFlavorHarmonyHitrace, 100, 7},
		{"Harmony FFRT execution", "H:[1,2,0]#FFRT任务|18446744073709551615|M0538|args=x", "H:FFRTworker|7|C38", types.TraceFFRTExecutorCPU, TraceFlavorHarmonyHitrace, 100, 9},
		{"Harmony FFRT submission and wake", "H:P[sq_1]|7|C38", "H:FFWK|7|C38", types.TraceFFRTExecutorCPU, TraceFlavorHarmonyHitrace, 100, 0},
		{"Harmony FFRT malformed identity", "H:FFRTworker|18446744073709551616|C38", "H:FFRTworker|8|M0538|C38", types.TraceFFRTExecutorCPU, TraceFlavorHarmonyHitrace, 100, 0},
		{"Harmony FFRT other thread", "H:FFRTworker|7|C38", "H:FFRTworker|7|C38", types.TraceFFRTExecutorCPU, TraceFlavorHarmonyHitrace, 200, 0},
		{"decode lookalike", "ImageDecoder", "Decoding preview bitmap", types.TraceImageDecode, TraceFlavorAndroidAtrace, 100, 0},
		{"JSON lookalike", "JSON.stringify", "cJSON_ParseMetadata", types.TraceJSONParse, TraceFlavorHarmonyHitrace, 100, 0},
		{"JSON marker on other thread", "JSON.parse", "child work", types.TraceJSONParse, TraceFlavorAndroidAtrace, 200, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := strings.Replace(string(fixture), artAppImageUpdatingMarker, tc.outer, 1)
			trace = strings.Replace(trace, artAppImageUpdatingMarker, tc.inner, 1)
			if strings.HasPrefix(tc.name, "guest") {
				trace = strings.NewReplacer("tracing_mark_write:", "print:", "B|100|", "B|3247|", "E|100", "E|3247").Replace(trace)
			}
			idx := buildTraceIndex(t, "decode-json.ftrace", trace)
			q := Query{PID: tc.pid, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, TraceFlavorHint: tc.flavor, Limit: 16}
			var rows []RootCauseRankItem
			for _, row := range BuildRootCauseRank(idx, q).Items {
				if row.Type == tc.token {
					rows = append(rows, row)
				}
			}
			if tc.ms == 0 && len(rows) == 0 {
				return
			}
			if tc.ms == 0 || len(rows) != 1 || rows[0].Thread.PID != tc.pid || rows[0].Rank <= 0 ||
				rows[0].RunningMs != tc.ms || RootCauseRankItemEffectiveImpactMs(rows[0]) != tc.ms || len(rows[0].MemberLineRanges) == 0 {
				t.Fatalf("expected measured Running %.3f ms for %s, got %+v", tc.ms, tc.token, rows)
			}
			q.View = "window_stats"
			account := Run(idx, q).TargetWindowStates
			if account == nil || account.DeterministicRunningStatus != types.TraceRunningWorkMeasured ||
				jointTimeNS(account.DeterministicRunningMs/1000) != jointTimeNS(tc.ms/1000) {
				t.Fatalf("thread work accounting disagrees with %s rank: %+v", tc.token, account)
			}
		})
	}
}
