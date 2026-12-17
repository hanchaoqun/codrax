package tool

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchCoreTopologyAuthority(t *testing.T) {
	base := t.TempDir()
	target, baseline := filepath.Join(base, "target.ftrace"), filepath.Join(base, "baseline.ftrace")
	const provided = "small=0-3,middle=4-6,big=7"
	const guess = "small=0-3,middle=4-5,big=6-7"
	tests := []struct{ name, path, fact, request, proposed, want string }{
		{"model guess", target, "", "Analyze the frame", guess, ""},
		{"source map supplied without model argument", target, provided, "", "", provided},
		{"source map wins over guess", target, provided, "", guess, provided},
		{"first side map is not a baseline map", baseline, provided, "", guess, ""},
		{"attached target path", "", provided, "", guess, provided},
		{"user supplied query argument", baseline, "", "Use core_topology=" + guess + " for this capture.", guess, guess},
		{"a partial user value cannot authorize a different map", target, "", "Use core_topology=" + guess + ".", "small=0-3,middle=4-5,big=6", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			frame := &types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{Path: target}, Baseline: &types.WorkbenchFrameSide{Path: baseline}}
			if tc.fact != "" {
				value, err := json.Marshal(tc.fact)
				if err != nil {
					t.Fatal(err)
				}
				frame.Target.Facts = map[string]json.RawMessage{"core_topology": value}
			}
			ctx := &types.BusContext{RepoRoot: base, AttachedHitraceSource: target}
			params := traceQueryParams{Path: tc.path, View: "window_stats", CoreTopology: tc.proposed}
			raw, err := json.Marshal(map[string]string{"path": tc.path, "view": "window_stats", "core_topology": tc.proposed})
			if err != nil {
				t.Fatal(err)
			}
			bound := bindWorkbenchCoreTopology(ctx, &types.RequestModel{RawRequest: tc.request}, frame, &params, raw)
			var persisted map[string]string
			if err := json.Unmarshal(bound, &persisted); err != nil {
				t.Fatal(err)
			}
			if params.CoreTopology != tc.want || persisted["core_topology"] != tc.want ||
				persisted["view"] != "window_stats" || persisted["path"] != tc.path {
				t.Fatalf("expected topology %q in both producer and receipt, got %q / %s", tc.want, params.CoreTopology, bound)
			}
			if _, ok := persisted["core_topology"]; tc.want == "" && ok {
				t.Fatal("unattributed argument retained in replay")
			}
		})
	}
}
