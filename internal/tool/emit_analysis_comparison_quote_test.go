package tool

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestComparisonFrameQuoteRepair(t *testing.T) {
	const a, b = "D:\\旧 版本\\a.data", "D:\\新 版本\\a.data"
	const request = "基线：" + a + " 帧1886\n当前：" + b + " 帧2207"
	for _, tc := range []struct{ name, raw, quote string }{
		{"labels", request, "帧1886"},
		{"wrong_side", request, b},
		{"other_label", request, "帧2207"},
		{"both", request, request},
		{"invented", request, "帧9999"},
		{"prefix", strings.Replace(request, a, a+".backup", 1), "帧1886"},
		{"ambiguous", strings.Replace(request, "\n", " ", 1), "帧1886"},
		{"interval", request + " from 1 to 2 seconds", "帧1886"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := map[string]any{"path": a, "source_quote": tc.quote}
			scope := map[string]any{"requested_scope": "unspecified", "confidence": 1, "comparison": map[string]any{
				"baseline": base, "current": map[string]any{"path": b, "source_quote": "帧2207"},
			}}
			if tc.name == "interval" {
				scope["requested_scope"], base["time_start"], base["time_end"] = "explicit_time_window", 1, 2
			}
			ctx := &types.BusContext{Mutable: types.NewMutableState(tc.raw)}
			out, err := (&EmitAnalysis{}).Execute(ctx, boundedScopeAuthorityPublicParams(t, scope, tc.raw))
			if err != nil || out.Success != (tc.name == "labels") {
				t.Fatalf("success=%v err=%v %s", out.Success, err, out.Summary)
			}
			if !out.Success {
				if out.Repair == nil || out.Repair.Code != EmitAnalysisComparisonScope || !slices.Equal(out.Repair.Fields, []string{"runtime_artifact_scope_profile"}) || !strings.Contains(out.Summary, "comparison.baseline.source_quote") {
					t.Fatalf("expected scope-only repair, got %+v %s", out.Repair, out.Summary)
				}
				return
			}
			got := ctx.Mutable.RequestModel().RuntimeArtifactScopeProfile
			if got.Comparison.Baseline.SourceQuote != a || got.Comparison.Current.SourceQuote != b || got.HasExplicitTimeWindows() || got.RequestedScope != types.RuntimeArtifactScopeUnspecified {
				t.Fatalf("incorrect path or window binding: %+v", got)
			}
		})
	}
}

func TestComparisonAdjacentIntervalQuote(t *testing.T) {
	const a, b = "/old.trace", "/new.trace"
	const old = "baseline frame Choreographer#doFrame 2207: tid 38526, window [15597105195000, 15597222887000) ns"
	const current = "target frame Choreographer#doFrame 1886: tid 33474, window [15461263530000, 15461385999000) ns"
	for _, nl := range []string{"\n", "\r\n"} {
		req := "current: " + b + nl + current + nl + "baseline: " + a + nl + old
		scope := map[string]any{"requested_scope": "explicit_time_window", "confidence": 1, "comparison": map[string]any{
			"baseline": map[string]any{"path": a, "source_quote": old, "time_start": 15597105195000, "time_end": 15597222887000},
			"current":  map[string]any{"path": b, "source_quote": current, "time_start": 15461263530000, "time_end": 15461385999000},
		}}
		ctx := &types.BusContext{Mutable: types.NewMutableState(req)}
		var draft map[string]any
		if err := json.Unmarshal(boundedScopeAuthorityPublicParams(t, scope, req), &draft); err != nil {
			t.Fatal(err)
		}
		draft["runtime_target_profile"] = map[string]any{"declaration": "named_target", "source_quote": current, "confidence": 1}
		target := map[string]any{"source": "user_explicit", "kind": "thread", "thread": "Choreographer#doFrame 1886", "pid": 33474, "confidence": 1}
		draft["runtime_targets"] = []any{target, map[string]any{"source": "user_explicit", "kind": "thread", "thread": "Choreographer#doFrame 2207", "pid": 38526, "confidence": 1}}
		raw, _ := json.Marshal(draft)
		out, err := (&EmitAnalysis{}).Execute(ctx, raw)
		if err != nil || !out.Success {
			t.Fatalf("adjacent interval: %v %s", err, out.Summary)
		}
		target["pid"] = 99999
		wrong, _ := json.Marshal(draft)
		rejected, err := (&EmitAnalysis{}).Execute(&types.BusContext{Mutable: types.NewMutableState(req)}, wrong)
		if err != nil || rejected.Success || !strings.Contains(rejected.Summary, "runtime_target") {
			t.Fatalf("unrelated TID bypassed validation: %v %s", err, rejected.Summary)
		}
		pair := ctx.Mutable.RequestModel().RuntimeArtifactScopeProfile.Comparison
		if pair.Baseline.SourceQuote != a+nl+old || pair.Current.SourceQuote != b+nl+current ||
			*pair.Baseline.TimeStart != 15597.105195 || *pair.Baseline.TimeEnd != 15597.222887 ||
			*pair.Current.TimeStart != 15461.26353 || *pair.Current.TimeEnd != 15461.385999 {
			t.Fatalf("lost original source, range or units: %+v", pair)
		}
	}
}
