package tracequery

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestNativeAPIWorkFamilyFollowsWorkbenchPrecedence(t *testing.T) {
	for _, tc := range []struct{ marker, want string }{
		{"MediaCodec::queueBuffer", types.TraceMediaCodec},
		{"ccodec::reconfigure", types.TraceMediaCodec},
		{"c2.android.avc.decoder", types.TraceMediaCodec},
		{"OH_AudioDecoder_PushInputBuffer(AudioTrack)", types.TraceMediaCodec},
		{"EGLSwapBuffersWithDamageKHR", types.TraceGraphicsAPIWork},
		{"glDrawArrays(texture_upload)", types.TraceGraphicsAPIWork},
		{"vkQueueSubmit2", types.TraceGraphicsAPIWork},
		{"glTexSubImage2D(queueBuffer)", "texture_upload"},
		{"UnknownAPI[Texture upload(12)]", ""},
		{"AHardwareBuffer_allocate", types.TraceGraphicsBufferWork},
		{"OH_NativeWindow_NativeWindowRequestBuffer", types.TraceGraphicsBufferWork},
		{"BufferQueue::dequeueBuffer", types.TraceGraphicsBufferWork},
		{"BitmapFactory::decode", types.TraceImageDecode},
		{"AudioTrack::write", types.TraceAudioProcessing},
		{"AAudioStream_requestStart", types.TraceAudioProcessing},
		{"OH_AudioCapturer_Start", types.TraceAudioProcessing},
		{"gpu native draw", ""},
		{"my_glFinish", ""},
		{"glFinishWrapper", ""},
		{"AudioTracker", ""},
		{"甲queueBuffer", ""},
	} {
		if got := nativeAPIWorkFamily(tc.marker); got != tc.want {
			t.Errorf("%q: family %q, want %q", tc.marker, got, tc.want)
		}
	}
}

func TestNativeAPIWorkRanksOnlyExclusiveRunning(t *testing.T) {
	base, err := os.ReadFile("testdata/art_app_image_update.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, outer, child, token string
		start, end, want          float64
		edit                      func(string) string
	}{
		{"Android codec", "MediaCodec::queueBuffer", "unrelated child", types.TraceMediaCodec, 5, 5.020, 7, nil},
		{"Harmony decoder", "H:[1,2,0]#OH_VideoDecoder_CreateByMime|M0538|args=x", "unrelated child", types.TraceMediaCodec, 5, 5.020, 7, nil},
		{"graphics with nested graphics", "eglSwapBuffers", "glFlush", types.TraceGraphicsAPIWork, 5, 5.020, 9, nil},
		{"native window buffer", "H:OH_NativeWindow_NativeWindowRequestBuffer", "unrelated child", types.TraceGraphicsBufferWork, 5, 5.020, 7, nil},
		{"guest audio physical TID", "AudioTrack::write", "unrelated child", types.TraceAudioProcessing, 5, 5.020, 7, func(s string) string { return strings.ReplaceAll(s, "|100", "|700") }},
		{"buffer D-state is not CPU", "dequeueBuffer", "unrelated child", types.TraceGraphicsBufferWork, 5, 5.020, 7, func(s string) string {
			return strings.Replace(s, "prev_state=S ==> next_comm=worker", "prev_state=D ==> next_comm=worker", 1)
		}},
		{"exactly 1ms", "AudioMixer::process", "unrelated child", types.TraceAudioProcessing, 5.005, 5.006, 1, nil},
		{"below 1ms", "AudioMixer::process", "unrelated child", types.TraceAudioProcessing, 5.005001, 5.006, 0, nil},
		{"wide window retains 1ms absolute admission", "AudioMixer::process", "unrelated child", types.TraceAudioProcessing, 5, 5.150, 7, nil},
		{"wait-only slice", "dequeueBuffer", "unrelated child", types.TraceGraphicsBufferWork, 5.006, 5.012, 0, nil},
		{"generic wrapper", "glFinishWrapper", "unrelated child", types.TraceGraphicsAPIWork, 5, 5.020, 0, nil},
		{"unclosed", "vkQueueSubmit", "unrelated child", types.TraceGraphicsAPIWork, 5, 5.020, 0, func(s string) string {
			return strings.ReplaceAll(s, "tracing_mark_write: E|100", "tracing_mark_write: I|100|unrelated|M38")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trace := strings.Replace(string(base), "AppImage:Updating", tc.outer, 1)
			trace = strings.Replace(trace, "AppImage:Updating", tc.child, 1)
			if tc.edit != nil {
				trace = tc.edit(trace)
			}
			path := filepath.Join(t.TempDir(), "native-api.ftrace")
			if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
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
			var found bool
			for _, row := range bundle.RootCauseRank.Items {
				if row.Type != tc.token {
					continue
				}
				if found || tc.want == 0 || row.Rank <= 0 || row.RunningMs != tc.want || row.EffectiveImpactMs != tc.want ||
					row.SleepMs != 0 || row.DStateMs != 0 || row.IOWaitMs != 0 || row.RunnableMs != 0 || row.LineStart <= 0 {
					t.Fatalf("unexpected %s rank=%d Running=%.6f effective=%.6f, want %.6f ms", row.Type, row.Rank, row.RunningMs, row.EffectiveImpactMs, tc.want)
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
