package tool

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

const dimensionPath452 = "$.requested_answer_dimensions.dimensions[]."

func TestHMC452AnalysisDimensionPlacement(t *testing.T) {
	raw, p := mixedRuntimePayload(t, "causal_attribution", false, true)
	raw += "; list IO groups with starts per group"
	dims := p["requested_answer_dimensions"].(map[string]any)
	count := map[string]any{"index": 5, "label": "starts", "source_quote": "starts per group", "role": "count", "required": true}
	roster := map[string]any{"index": 6, "label": "groups", "source_quote": "IO groups", "role": "member_set", "required": true}
	dims["dimensions"] = append(dims["dimensions"].([]any), count, roster)
	p["runtime_roster"] = map[string]any{"level": "query_groups", "population_id": "io_inflight_groups"}
	p["runtime_group_metric"] = map[string]any{"roster_index": 6, "metric": "issue_count"}
	ctx := &types.BusContext{Mutable: types.NewMutableState(raw)}
	ctx.Mutable.SetPerfTrace(&types.PerfBundle{Meta: types.PerfMeta{Source: "attached.systrace", Signals: []string{"sched_switch"}}})
	tool := &EmitAnalysis{}
	data, _ := json.Marshal(p)
	before := string(data)
	r, err := tool.Execute(ctx, data)
	if err == nil || r.Success || r.Repair == nil || string(data) != before || ctx.Mutable.RequestModel() != nil {
		t.Fatalf("misplaced objects must reject without mutation: %v / %+v", err, r)
	}
	paths := []string{"$.runtime_group_metric", "$.runtime_roster"}
	surface, ok := types.ToolJSONSurfaceDescriptorFromToolRepair(r.ToolName, r.Repair)
	if !ok || !slices.Equal(surface.FailingFieldPaths, paths) || !slices.Equal(r.Repair.Fields, paths) {
		t.Fatalf("only the submitted coordinates failed: %v / %v", surface.FailingFieldPaths, r.Repair.Fields)
	}
	for _, text := range []string{r.Summary, r.Repair.Hint, err.Error(), string(tool.Parameters())} {
		for _, want := range []string{dimensionPath452 + "runtime_roster", dimensionPath452 + "runtime_group_metric", "role=member_set", "role=count", "roster_index"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in placement guidance", want)
			}
		}
		if strings.Contains(text, "remove every one") || strings.Contains(text, "dimensions[0]") {
			t.Fatal("cannot delete the request or select a row")
		}
	}
	// Placement is not validation. Only an explicit, correctly linked retry
	// may publish the two requested dimensions alongside the original three.
	count["runtime_group_metric"], roster["runtime_roster"] = p["runtime_group_metric"], p["runtime_roster"]
	delete(p, "runtime_group_metric")
	delete(p, "runtime_roster")
	roster["index"] = 7
	data, _ = json.Marshal(p)
	if r, _ := tool.Execute(ctx, data); r.Success || ctx.Mutable.RequestModel() != nil || !strings.Contains(r.Summary, "runtime_group_metric") {
		t.Fatal("invalid parent accepted or rejected for the wrong reason")
	}
	roster["index"] = 6
	data, _ = json.Marshal(p)
	r, err = tool.Execute(ctx, data)
	rm := ctx.Mutable.RequestModel()
	if err != nil || !r.Success || rm == nil || rm.RequestedAnswerDimensions == nil {
		t.Fatalf("explicit retry failed: %v / %s", err, r.Summary)
	}
	rows := rm.RequestedAnswerDimensions.Dimensions
	if len(rows) != 5 || rows[3].Index != 5 || !rows[3].HasValidGroupMetric(rows) || rows[3].RuntimeGroupMetric.Metric != types.RuntimeIssueCount {
		t.Fatalf("lost dimensions on retry: %+v", rows)
	}
}

func TestHMC452AnalysisPlacementBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
	}{
		{"one", `{"runtime_roster":{}}`, "runtime_roster"},
		{"extra", `{"extra":true,"runtime_group_metric":{}}`, "runtime_group_metric"},
		{"occupied", `{"runtime_roster":{},"requested_answer_dimensions":{"dimensions":[{"RUNTIME_ROSTER":null}]}}`, "runtime_roster"},
		{"duplicate", `{"runtime_roster":null,"runtime_roster":{},"rationale":"normalized"}`, "runtime_roster"},
		{"nested", `{"runtime_target_profile":{"runtime_roster":{}}}`, ""},
		{"literal", `{"dimensions.runtime_group_metric":{}}`, ""},
		{"ambiguous", `{"role":"count","index":6}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &types.BusContext{Mutable: types.NewMutableState("classify")}
			r, err := (&EmitAnalysis{}).Execute(ctx, json.RawMessage(tc.raw))
			if err == nil || r.Success || r.Repair == nil || ctx.Mutable.RequestModel() != nil {
				t.Fatalf("strict rejection lost: %v", err)
			}
			h := r.Repair.Hint
			if tc.want == "" {
				if strings.Contains(h, dimensionPath452) {
					t.Fatalf("guessed a dimension: %s", h)
				}
				return
			}
			if !strings.Contains(h, dimensionPath452+tc.want) || !strings.Contains(h, "do not overwrite") ||
				strings.Contains(h, " -> ") || tc.name == "extra" && !strings.Contains(h, "extra") {
				t.Fatalf("unsafe or incomplete placement guidance: %s", h)
			}
		})
	}
}

func TestHMC452ArrayItemOwner(t *testing.T) {
	const item = `"rows":{"type":"array","items":{"properties":{"key":{"type":"string"}}}}`
	const path = "$.rows[].key"
	for _, tc := range []struct {
		name, fields string
		hidden, want bool
	}{
		{"unique", item, false, true},
		{"hidden", item, true, false},
		{"omitted", "", false, false},
		{"second-owner", item + `,"other":{"properties":{"key":{"type":"string"}}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := strictDecodePlacement{
				schema:         json.RawMessage(`{"properties":{` + tc.fields + `}}`),
				offered:        func(parent, key string) bool { return !tc.hidden || key != "rows" },
				arrayItemHints: map[string]string{path: path},
			}
			_, r, err := decodeStrictNormalizedToolParams("example", json.RawMessage(`{"key":"example"}`), &struct{}{}, nil, p)
			if err == nil || r == nil || r.Success || strings.Contains(r.Summary, path) != tc.want || strings.Contains(r.Summary, " -> ") {
				t.Fatalf("unexpected array guidance: %v", err)
			}
		})
	}
}
