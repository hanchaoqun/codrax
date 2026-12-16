package tool

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestVerifiedWorkbenchCompletionRestoresOmittedReceipts(t *testing.T) {
	ctx := nativeMeasurementHandoffContext(t)
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}},
	}}
	choices := NativeFactHandoffChoices(ctx)
	p := &completionNativeFactHandoff{Interpretation: json.RawMessage(`"current finding"`)}
	got, err := completionNativeFactHandoffSelection(ctx, p)
	if err != nil || got.Interpretation != "current finding" || len(got.AnswerDisplay) != 0 ||
		!reflect.DeepEqual(got.RuntimeMeasurements, choices[:min(16, len(choices))]) {
		t.Fatalf("omitted receipt recovery: %+v, %v", got, err)
	}
	p.RuntimeMeasurements = []types.AnswerRuntimeMeasurementReceipt{{ObservationID: "missing", View: types.RuntimeMeasurementTimeline}}
	if _, err := completionNativeFactHandoffSelection(ctx, p); err == nil {
		t.Fatal("accepted an explicit unknown observation")
	}
}

func TestWorkbenchCompletionBindsOnlyExplicitMisplacedMeasurements(t *testing.T) {
	ctx := nativeMeasurementHandoffContext(t)
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{}}
	choices := NativeFactHandoffChoices(ctx)[:2]
	emit := &EmitInvestigationComplete{}
	for _, tc := range []struct {
		name    string
		handoff any
		root    any
		wantErr string
	}{
		{"misplaced", map[string]any{"interpretation": "investigation"}, choices, ""},
		{"no explicit selection", map[string]any{"interpretation": "investigation"}, nil, "native_fact_handoff.runtime_measurements: empty_selection"},
		{"no handoff", nil, choices, "unknown field"},
		{"both locations", map[string]any{"interpretation": "investigation", "runtime_measurements": choices}, choices, "unknown field"},
		{"compact and expanded selection", map[string]any{"interpretation": "investigation", "measurement_refs": []string{NativeFactMeasurementRef(choices[0])}}, choices, "unknown field"},
		{"invalid selection", map[string]any{"interpretation": "investigation"}, []map[string]string{{"observation_id": "unknown", "view": "timeline"}}, "unknown_id"},
		{"unknown field retained", map[string]any{"interpretation": "investigation", "unexpected": true}, choices, "unknown field"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"reason": "done", "confidence": "medium", "result_kind": "resolved"}
			if tc.handoff != nil {
				fields["native_fact_handoff"] = tc.handoff
			}
			if tc.root != nil {
				fields["runtime_measurements"] = tc.root
			}
			raw, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			params, _, err := decodeEmitInvestigationCompleteParamsStrict(ctx, emit.Name(), raw, emit.Parameters())
			var selected *types.InvestigationNativeFactHandoff
			if err == nil {
				selected, err = completionNativeFactHandoffSelection(ctx, params.NativeFactHandoff, params.Reason)
			}
			if tc.wantErr == "" {
				if err != nil || selected == nil || !reflect.DeepEqual(selected.RuntimeMeasurements, choices) || selected.Interpretation != "investigation" {
					t.Fatalf("explicit selections or interpretation changed: %+v, %v", selected, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestWorkbenchCompletionPreservesAssignedReferencesAndRejectsUnassigned(t *testing.T) {
	ctx := nativeMeasurementHandoffContext(t)
	if ctx.AnalysisIR == nil {
		ctx.AnalysisIR = &types.AnalysisIR{}
	}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{}}
	choice := NativeFactHandoffChoices(ctx)[0]
	const ref = "target-4179-original.json#frame_analysis/supply/compute_saved_ns"
	const extra = "trace_query:event_search|target.ftrace|2500.495095-2500.623095|storage_endpoints_matched_0"
	handoff := map[string]any{
		"interpretation_role":  "independent_analysis",
		"interpretation_units": []map[string]any{{"text": "供给缺口属于估算", "support_refs": []string{ref}}},
		"support_refs":         []string{ref},
		"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{choice},
	}
	emit := &EmitInvestigationComplete{}
	decode := func() (emitInvestigationCompleteParams, *types.ToolResult, error) {
		params, err := json.Marshal(map[string]any{"reason": "frame", "confidence": "medium", "native_fact_handoff": handoff})
		if err != nil {
			t.Fatal(err)
		}
		return decodeEmitInvestigationCompleteParamsStrict(ctx, emit.Name(), params, emit.Parameters())
	}
	got, _, err := decode()
	if err != nil || got.NativeFactHandoff == nil || len(got.NativeFactHandoff.RuntimeMeasurements) != 1 ||
		got.NativeFactHandoff.RuntimeMeasurements[0] != choice || len(got.NativeFactHandoff.InterpretationUnits) != 1 ||
		got.NativeFactHandoff.InterpretationUnits[0].SupportRefs[0] != ref {
		t.Fatalf("lost selected measurement or its assigned reference: %+v %v", got.NativeFactHandoff, err)
	}
	handoff["support_refs"] = []string{ref, extra}
	delete(handoff, "runtime_measurements")
	_, fail, err := decode()
	if err == nil || fail == nil || fail.Success || !strings.Contains(fail.Summary, "interpretation_units") || !strings.Contains(fail.Summary, "runtime_measurements") {
		t.Fatalf("missing targeted repair for the actual pair submission shape: %+v %v", fail, err)
	}
	handoff["support_refs"] = []string{ref}
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = nil
	if _, _, err := decode(); err == nil {
		t.Fatal("Workbench-only normalization reached a personal investigation")
	}
}

func TestWorkbenchCompletionMovesUnambiguousInterpretationFields(t *testing.T) {
	ctx := nativeMeasurementHandoffContext(t)
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = &types.NativeFrameSelection{Workbench: &types.WorkbenchFrameResult{}}
	choice := NativeFactHandoffChoices(ctx)[0]
	handoff := map[string]any{"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{choice}}
	fields := map[string]any{
		"reason": "investigation complete", "native_fact_handoff": handoff,
		"interpretation_role":  "independent_analysis",
		"interpretation_units": []map[string]any{{"text": "The phase excess is measured; the dependency is unresolved."}},
	}
	emit := &EmitInvestigationComplete{}
	decode := func() (emitInvestigationCompleteParams, *types.ToolResult, error) {
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return decodeEmitInvestigationCompleteParamsStrict(ctx, emit.Name(), raw, emit.Parameters())
	}
	got, _, err := decode()
	if err != nil || got.NativeFactHandoff == nil || len(got.NativeFactHandoff.InterpretationUnits) != 1 ||
		got.NativeFactHandoff.RuntimeMeasurements[0] != choice {
		t.Fatalf("explicit findings and evidence were not retained: %+v, %v", got, err)
	}
	handoff["interpretation_role"] = "native_fact_restatement"
	if _, _, err := decode(); err == nil {
		t.Fatal("accepted ambiguous interpretation role")
	}
}
