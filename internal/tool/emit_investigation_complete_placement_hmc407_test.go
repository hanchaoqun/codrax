package tool

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC407CompletionPublicFieldLocations(t *testing.T) {
	for _, tc := range []struct {
		name      string
		misplaced []string
		conflict  bool
	}{
		{"split_handoff", []string{"interpretation_role", "interpretation_units", "runtime_measurements"}, false},
		{"one", []string{"interpretation_role"}, false},
		{"other_sibling", []string{"interpretation"}, false},
		{"occupied", []string{"interpretation_role", "interpretation_units"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := nativeMeasurementHandoffContext(t)
			selection := NativeFactHandoffChoices(ctx)[:1]
			h := map[string]any{
				"runtime_measurements": selection,
				"answer_display":       []any{},
				"interpretation_role":  "independent_analysis",
				"interpretation_units": []any{map[string]any{"text": "No evidence of a specific dependency."}},
				"interpretation":       "Legacy analysis.",
			}
			call := map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "lifecycle", "native_fact_handoff": h}
			var paths []string
			for _, key := range tc.misplaced {
				call[key] = h[key]
				delete(h, key)
				paths = append(paths, "$."+key)
			}
			if tc.conflict {
				h["interpretation_role"] = "native_fact_restatement"
			}
			raw, _ := json.Marshal(call)
			result, err := (&EmitInvestigationComplete{}).Execute(ctx, raw)
			if err == nil || result.Success || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil || ctx.Mutable.IsInvestigationComplete() || result.Repair == nil {
				t.Fatalf("misplaced fields must reject without publishing: %v %s", err, result.Summary)
			}
			surface, ok := types.ToolJSONSurfaceDescriptorFromToolRepair(result.ToolName, result.Repair)
			if !ok || !reflect.DeepEqual(surface.FailingFieldPaths, paths) {
				t.Errorf("failure paths=%v, want only submitted locations %v", surface.FailingFieldPaths, paths)
			}
			for _, text := range []string{result.Summary, err.Error(), result.Repair.Hint} {
				if strings.Contains(text, "remove every one") {
					t.Errorf("deletion contradicts relocation: %s", text)
				}
				for _, key := range tc.misplaced {
					mapping := "$." + key + " -> $.native_fact_handoff." + key
					if tc.conflict && key == "interpretation_role" {
						if strings.Contains(text, mapping) || !strings.Contains(text, "do not overwrite") {
							t.Errorf("existing nested value must not be replaced: %s", text)
						}
					} else if !strings.Contains(text, mapping) {
						t.Errorf("missing relocation %s: %s", mapping, text)
					}
				}
			}
			if tc.conflict {
				return
			}
			// Only an explicit, corrected submission can supply the role.
			for _, key := range tc.misplaced {
				h[key] = call[key]
				delete(call, key)
			}
			raw, _ = json.Marshal(call)
			result, err = (&EmitInvestigationComplete{}).Execute(ctx, raw)
			got := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
			if err != nil || !result.Success || got == nil || got.InterpretationRole != types.InvestigationIndependentAnalysis || len(got.InterpretationUnits) != 1 {
				t.Fatalf("explicit retry lost the published analysis: %v %s", err, result.Summary)
			}
		})
	}
}

func TestHMC407CompletionNoGuessedMoves(t *testing.T) {
	for _, tc := range []struct {
		name, raw, path  string
		withoutSelection bool
	}{
		{"nested", `{"native_fact_handoff":{"interpretation_units":[{"text":"opinion","interpretation_role":"independent_analysis"}]}}`, "$.native_fact_handoff.interpretation_units[0].interpretation_role", false},
		{"dotted_literal", `{"native_fact_handoff.interpretation_role":"independent_analysis"}`, `$["native_fact_handoff.interpretation_role"]`, false},
		{"array_member", `{"row_indices":[0]}`, "$.row_indices", false},
		{"not_offered", `{"interpretation_role":"independent_analysis"}`, "$.interpretation_role", true},
		{"occupied_alias", `{"native_fact_handoff":{"INTERPRETATION_ROLE":"native_fact_restatement"},"interpretation_role":"independent_analysis"}`, "$.interpretation_role", false},
		{"null_parent", `{"interpretation_role":"independent_analysis","native_fact_handoff":null}`, "$.interpretation_role", false},
		{"duplicate_parent", `{"native_fact_handoff":{"interpretation_role":"native_fact_restatement"},"native_fact_handoff":{},"interpretation_role":"independent_analysis"}`, "$.interpretation_role", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &types.BusContext{Mutable: types.NewMutableState("No current measurements")}
			if !tc.withoutSelection {
				ctx = nativeMeasurementHandoffContext(t)
			}
			result, err := (&EmitInvestigationComplete{}).Execute(ctx, json.RawMessage(tc.raw))
			if err == nil || result.Success || result.Repair == nil || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
				t.Fatalf("invalid handoff escaped strict rejection: %v %s", err, result.Summary)
			}
			surface, ok := types.ToolJSONSurfaceDescriptorFromToolRepair(result.ToolName, result.Repair)
			if !ok || !reflect.DeepEqual(surface.FailingFieldPaths, []string{tc.path}) {
				t.Errorf("failure paths=%v, want %s", surface.FailingFieldPaths, tc.path)
			}
			if strings.Contains(result.Summary+result.Repair.Hint+err.Error(), " -> ") {
				t.Errorf("unsafe relocation advice: %s", result.Summary)
			}
		})
	}
}

func TestHMC407CompletionNoRoleInheritanceAcrossRetries(t *testing.T) {
	ctx := nativeMeasurementHandoffContext(t)
	handoff := map[string]any{
		"runtime_measurements": NativeFactHandoffChoices(ctx)[:1],
		"interpretation_units": []any{map[string]any{"text": "Independent observations."}},
	}
	call := map[string]any{
		"confidence": "high", "result_kind": "resolved", "reason": "lifecycle",
		"native_fact_handoff": handoff, "interpretation_role": "independent_analysis",
		"extra_invalid_field": true,
	}
	raw, _ := json.Marshal(call)
	result, err := (&EmitInvestigationComplete{}).Execute(ctx, raw)
	if err == nil || result.Success || !strings.Contains(result.Summary, "extra_invalid_field") ||
		!strings.Contains(result.Summary, "$.interpretation_role -> $.native_fact_handoff.interpretation_role") {
		t.Fatalf("mixed unknowns lost the separate actions: %v %s", err, result.Summary)
	}
	// Older clients may resubmit a legal legacy handoff with no declared
	// role. The rejected call must never lend its role to that submission.
	delete(call, "interpretation_role")
	delete(call, "extra_invalid_field")
	raw, _ = json.Marshal(call)
	result, err = (&EmitInvestigationComplete{}).Execute(ctx, raw)
	got := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	if err != nil || !result.Success || got == nil || got.InterpretationRole != "" {
		t.Fatalf("legacy submission inherited a prior role: %v %s", err, result.Summary)
	}
}
