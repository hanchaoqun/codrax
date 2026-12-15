package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHMC407PublicGroupMetricRequest(t *testing.T) {
	for _, mode := range []string{"valid", "wrong_role", "wrong_metric", "untyped_parent", "wrong_parent", "collapsed_parent"} {
		t.Run(mode, func(t *testing.T) {
			raw, p := mixedRuntimePayload(t, "causal_attribution", false, true)
			raw += "; list the IO groups with starts per group"
			dims := p["requested_answer_dimensions"].(map[string]any)
			roster := map[string]any{"index": 6, "label": "rows", "source_quote": "IO groups", "role": "member_set", "required": true, "runtime_roster": map[string]any{"level": "query_groups", "population_id": "io_inflight_groups"}}
			metric := map[string]any{"roster_index": 6, "metric": "issue_count"}
			count := map[string]any{"index": 5, "label": "count", "source_quote": "starts per group", "role": "count", "required": true, "runtime_group_metric": metric}
			switch mode {
			case "collapsed_parent":
				// A duplicate population can disappear during normalization.
				first := map[string]any{"index": 4, "label": "rows", "source_quote": "IO groups", "role": "member_set", "required": true, "runtime_roster": roster["runtime_roster"]}
				dims["dimensions"] = append(dims["dimensions"].([]any), first)
			case "wrong_role":
				count["role"] = "other"
			case "wrong_metric":
				metric["metric"] = "unpublished"
			case "untyped_parent":
				delete(roster, "runtime_roster")
			case "wrong_parent":
				metric["roster_index"] = 3
			}
			dims["dimensions"] = append(dims["dimensions"].([]any), count, roster)
			ok, msg, rm := executeMixedRuntime(t, raw, p)
			if mode != "valid" {
				if ok || !strings.Contains(msg, "runtime_group_metric") {
					t.Fatalf("invalid mapping accepted or unrelated rejection: %s", msg)
				}
				return
			}
			if !ok {
				t.Fatal(msg)
			}
			wire, _ := json.Marshal(rm.RequestedAnswerDimensions)
			if !strings.Contains(string(wire), "\"runtime_group_metric\"") {
				t.Fatal("group metric lost in normalization")
			}
		})
	}
}
