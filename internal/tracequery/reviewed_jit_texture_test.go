package tracequery

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestReviewedJITAndTextureUseExactExclusiveRunning(t *testing.T) {
	base, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	art := "JIT compiling void app.draw() (kind=optimized) from /data/app/base.apk"
	for _, tc := range []struct {
		name, outer, child, token, legacy string
		end, want                         float64
	}{
		{"ART execution", art, "unrelated child", types.TraceMeasuredJITCompile, "jit_compile", 5.020, 7},
		{"Ark frontend", "H:[1,2,0]#JIT::Compiler frontend|M0538|args=x", "unrelated child", types.TraceMeasuredJITCompile, "jit_compile", 5.020, 7},
		{"Ark backend nested in frontend", "H:JIT::Compiler backend", "H:JIT::Compiler frontend", types.TraceMeasuredJITCompile, "jit_compile", 5.020, 9},
		{"Ark outer dispatch", "H:JIT::Compile:method", "unrelated child", types.TraceMeasuredJITCompile, "", 5.020, 0},
		{"ART missing compiler kind", "JIT compiling void app.draw() from /a", "unrelated child", types.TraceMeasuredJITCompile, "", 5.020, 0},
		{"native upload remains above absolute threshold in wide window", "Texture upload(99) 128x64", "unrelated child", types.TraceMeasuredTextureUpload, "texture_upload", 5.160, 7},
		{"native upload excludes unrelated child", "glTexSubImage2D", "unrelated child", types.TraceMeasuredTextureUpload, "texture_upload", 5.020, 7},
		{"HWUI typed upload excludes unrelated child", "CPU -> gralloc transfer (128x64)", "unrelated child", types.TraceMeasuredTextureUpload, "texture_upload", 5.020, 7},
		{"same upload under nested HWUI and API markers", "CPU -> gralloc transfer (128x64)", "glTexSubImage2D", types.TraceMeasuredTextureUpload, "texture_upload", 5.020, 9},
		{"graphics API argument is only context", "glDrawArrays(texture_upload)", "unrelated child", types.TraceMeasuredTextureUpload, "", 5.020, 0},
		{"unrecognized upload suffix", "glTexImage2DWrapper", "unrelated child", types.TraceMeasuredTextureUpload, "", 5.020, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := strings.Replace(string(base), "AppImage:Updating", tc.outer, 1)
			data = strings.Replace(data, "AppImage:Updating", tc.child, 1)
			path := filepath.Join(t.TempDir(), "reviewed-cpu.ftrace")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			q := Query{View: "frame_root_cause_bundle", PID: 100, TimeStart: 5, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true}
			bundle := Run(idx, q).FrameRootCauseBundle
			if bundle == nil || bundle.RootCauseRank == nil {
				t.Fatal("missing production rank")
			}
			var found bool
			for _, row := range bundle.RootCauseRank.Items {
				if row.Type == tc.legacy && row.Rank > 0 {
					t.Fatalf("legacy semantic measurement also ranked: %s %.3f ms", row.Type, row.EffectiveImpactMs)
				}
				if row.Type != tc.token {
					continue
				}
				if found || tc.want == 0 || row.Rank <= 0 || row.RunningMs != tc.want || row.EffectiveImpactMs != tc.want ||
					row.SleepMs != 0 || row.RunnableMs != 0 || row.LineStart <= 0 {
					t.Fatalf("unexpected %s rank=%d Running=%.6f effective=%.6f, want %.6f ms", row.Type, row.Rank,
						row.RunningMs, row.EffectiveImpactMs, tc.want)
				}
				found = true
			}
			if found != (tc.want > 0) {
				t.Fatalf("%s found=%v, want %.6f ms", tc.token, found, tc.want)
			}
			if tc.want > 0 {
				account := bundle.TargetWindowStates
				if account == nil || math.Round(account.DeterministicRunningMs*1e6) != tc.want*1e6 {
					t.Fatalf("expected %.6f ms in the deterministic Running account", tc.want)
				}
			}
		})
	}
}
