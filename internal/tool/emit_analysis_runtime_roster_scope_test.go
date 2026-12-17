package tool

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestEmitAnalysisRuntimeRosterScopePublic(t *testing.T) {
	parents := map[string]string{"layer": "block", "endpoint_family": "block_bio", "device": "8,0", "operation": "R"}
	for _, tc := range []struct {
		name, role string
		scope      *types.RuntimeRosterRequest
		valid      bool
	}{
		{"legacy", "member_set", nil, true}, {"groups", "member_set", &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: "io_inflight_groups"}, true},
		{"scoped child", "member_set", &types.RuntimeRosterRequest{Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: parents}, true},
		{"wrong role", "observed_value", &types.RuntimeRosterRequest{Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: parents}, false},
		{"unspecified family", "member_set", &types.RuntimeRosterRequest{Level: "query_groups"}, false},
		{"partial group key", "member_set", &types.RuntimeRosterRequest{Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: map[string]string{"device": "8,0"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, p := mixedRuntimePayload(t, "causal_attribution", false, true)
			quote := "list the native read roster for device 8,0"
			raw += "; " + quote
			dims := p["requested_answer_dimensions"].(map[string]any)
			row := map[string]any{"index": 4, "label": "IO read roster", "role": tc.role, "source_quote": quote, "required": true}
			if tc.scope != nil {
				row["runtime_roster"] = tc.scope
			}
			dims["dimensions"] = append(dims["dimensions"].([]any), row)
			ok, msg, rm := executeMixedRuntime(t, raw, p)
			if ok != tc.valid {
				t.Fatalf("got %t want %t: %s", ok, tc.valid, msg)
			}
			if !tc.valid {
				if !strings.Contains(msg, "runtime_roster") {
					t.Fatalf("failed elsewhere: %s", msg)
				}
				return
			}
			if rm == nil || rm.RequestedAnswerDimensions == nil || len(rm.RequestedAnswerDimensions.Dimensions) != 4 || !reflect.DeepEqual(tc.scope, rm.RequestedAnswerDimensions.Dimensions[3].RuntimeRoster) {
				t.Fatal("roster scope did not survive public analysis normalization")
			}
		})
	}
	emitAnalysisSchemaOnce.Do(buildEmitAnalysisSchema)
	var schema map[string]any
	if err := json.Unmarshal(emitAnalysisSchemaCache, &schema); err != nil {
		t.Fatal(err)
	}
	props := schema["properties"].(map[string]any)["requested_answer_dimensions"].(map[string]any)["properties"].(map[string]any)["dimensions"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)["runtime_roster"].(map[string]any)
	if props["description"] != types.RuntimeRosterTeaching || !reflect.DeepEqual(props["required"], []any{"level", "population_id"}) {
		t.Fatal("schema and validator disagree")
	}
}
