package tool

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestInvestigationCompletionPatchPreservesIndependentFindings(t *testing.T) {
	ctx := &types.BusContext{Mutable: types.NewMutableState("frame comparison"), PipelineStage: types.StageExplore}
	draft := json.RawMessage(`{"reason":"ready","confidence":"medium","result_kind":"resolved","native_fact_handoff":{"runtime_measurements":[],"interpretation_units":[{"text":"measured excess","support_refs":["verified-ref"]}]}}`)
	field := "/native_fact_handoff/runtime_measurements"
	retainCompletionRepair(ctx, draft, nil, []string{field})
	update := json.RawMessage(`{"repair_patch":{"/native_fact_handoff/runtime_measurements":[{"observation_id":"current","view":"summary"}]}}`)
	got, err := applyInvestigationCompletionPatch(ctx, update)
	if err != nil {
		t.Fatal(err)
	}
	var result emitInvestigationCompleteRawParams
	if err := json.Unmarshal(got, &result); err != nil {
		t.Fatal(err)
	}
	handoff := result.NativeFactHandoff
	if result.Reason != "ready" || handoff.RuntimeMeasurements[0].ObservationID != "current" ||
		handoff.InterpretationUnits[0].Text != "measured excess" ||
		!reflect.DeepEqual(handoff.InterpretationUnits[0].SupportRefs, []string{"verified-ref"}) {
		t.Fatalf("patch lost a validated sibling: %s", got)
	}
	if _, err := applyInvestigationCompletionPatch(ctx, json.RawMessage(`{"repair_patch":{"/reason":"rewrite"}}`)); err == nil || !strings.Contains(err.Error(), "cannot edit") {
		t.Fatalf("unrelated rewrite not rejected: %v", err)
	}
	ctx.Mutable.ResetDispatchToolResults()
	if _, err := applyInvestigationCompletionPatch(ctx, update); err == nil {
		t.Fatal("new dispatch inherited the preceding repair draft")
	}
}

func TestInvestigationCompletionEmptySelectionRepairReusesCurrentObservations(t *testing.T) {
	ctx := nativeMeasurementHandoffContext(t)
	ctx.PipelineStage = types.StageExplore
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}},
	}}
	emit := &EmitInvestigationComplete{}
	draft := json.RawMessage(`{"reason":"ready","confidence":"medium","result_kind":"resolved","native_fact_handoff":{"runtime_measurements":[],"interpretation":"The matched phase excess is measured."}}`)
	rejection, err := emit.Execute(ctx, draft)
	if err != nil || rejection.Success || !strings.Contains(rejection.Summary, "empty_selection") || rejection.Repair == nil {
		t.Fatalf("expected archived empty selection rejection with a narrow fix: %+v %v", rejection, err)
	}
	choice := NativeFactHandoffChoices(ctx)[0]
	patch, err := json.Marshal(map[string]any{"repair_patch": map[string]any{
		"/native_fact_handoff/runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{choice},
	}})
	if err != nil {
		t.Fatal(err)
	}
	merged, err := applyInvestigationCompletionPatch(ctx, patch)
	if err != nil {
		t.Fatal(err)
	}
	params, _, err := decodeEmitInvestigationCompleteParamsStrict(ctx, emit.Name(), merged, emit.Parameters())
	if err != nil {
		t.Fatal(err)
	}
	selected, err := completionNativeFactHandoffSelection(ctx, params.NativeFactHandoff)
	if err != nil || selected.Interpretation != "The matched phase excess is measured." || len(selected.RuntimeMeasurements) != 1 ||
		selected.RuntimeMeasurements[0].ObservationID != choice.ObservationID {
		t.Fatalf("patched archive shape lost the interpretation or current receipt: %+v %v", selected, err)
	}
}
