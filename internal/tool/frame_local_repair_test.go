package tool

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameLocalRepairProfileAndDependentTargets(t *testing.T) {
	prev := CurrentAnalysisLimits()
	t.Cleanup(func() { SetAnalysisLimits(prev) })
	SetAnalysisLimits(AnalysisLimits{WarnBelowKeywords: 0, RejectBelowKeywords: 0})
	var draft map[string]any
	if err := json.Unmarshal([]byte(withV4Required(`{"intent":"explain","scenario":"generic","complexity":"moderate","keywords":["runtime","profile"],"entities":["trace"],"question_kind":"mechanism"}`)), &draft); err != nil {
		t.Fatal(err)
	}
	draft["runtime_artifact_scope_profile"] = map[string]any{}
	draft["runtime_target_profile"] = map[string]any{}
	for _, frame := range []bool{false, true} {
		draft["runtime_question_profile"] = map[string]any{"frame_causality_requested": frame}
		raw, _ := json.Marshal(draft)
		ctx := &types.BusContext{Mutable: types.NewMutableState("explain the runtime profile")}
		res, err := (&EmitAnalysis{}).Execute(ctx, raw)
		if err != nil || res.Success {
			t.Fatalf("bad profile accepted: %+v %v", res, err)
		}
		if !frame && res.Repair != nil {
			t.Fatal("non-frame entered local repair")
		}
		if frame && (res.Repair == nil || res.Repair.Code != EmitAnalysisFrameDecisions || !slices.Equal(res.Repair.Fields, []string{"runtime_artifact_scope_profile", "runtime_target_profile", "runtime_targets", "runtime_question_profile", "requested_answer_dimensions"})) {
			t.Fatalf("missing dependent fields: %+v %s", res.Repair, res.Summary)
		}
	}
}

func TestFrameLocalRepairCaliberKeepsModelIndex(t *testing.T) {
	ctx := &types.BusContext{Mutable: types.NewMutableState("frame")}
	result, err := (&EmitAnswerDocument{}).Execute(ctx, json.RawMessage(`{"blocks":[{"kind":"summary","id":"finding","text":"measured wait","trace_causal_claim_caliber":"bounded_candidate"}]}`))
	if err != nil || result.Success || result.Repair == nil || result.Repair.Code != InvalidTraceCaliber || !slices.Equal(result.Repair.Fields, []string{"blocks[0].trace_causal_claim_caliber"}) {
		t.Fatalf("wrong repair %+v %v %s", result.Repair, err, result.Summary)
	}
}
