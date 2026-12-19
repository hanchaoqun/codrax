package tool

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC444NestedTopLevelFieldsPublic(t *testing.T) {
	for _, tc := range []struct {
		name, raw, path, key string
		execute              func(*types.BusContext, json.RawMessage) (types.ToolResult, error)
	}{
		{"analysis", `{"runtime_target_profile":{"declaration":"named_target","runtime_targets":[{"pid":13}]}}`, "$.runtime_target_profile.runtime_targets", "runtime_targets", (&EmitAnalysis{}).Execute},
		{"completion", `{"evidence_floor_waiver":{"result_kind":"resolved"}}`, "$.evidence_floor_waiver.result_kind", "result_kind", (&EmitInvestigationComplete{}).Execute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &types.BusContext{Mutable: types.NewMutableState("test")}
			raw := json.RawMessage(tc.raw)
			res, err := tc.execute(ctx, raw)
			move := tc.path + " -> $." + tc.key
			if err == nil || res.Success || res.Repair == nil || !slices.Contains(res.Repair.Fields, tc.path) ||
				!strings.Contains(res.Repair.Hint, move) || !strings.Contains(res.Summary, move) || !strings.Contains(err.Error(), move) ||
				ctx.Mutable.RequestModel() != nil || string(raw) != tc.raw {
				t.Fatalf("need rejected path + top-level correction, got %v / %s", err, res.Summary)
			}
			surface, ok := types.ToolJSONSurfaceDescriptorFromToolRepair(res.ToolName, res.Repair)
			if !ok || !slices.Equal(surface.FailingFieldPaths, []string{tc.path}) {
				t.Errorf("only the submitted path failed, got %+v", surface.FailingFieldPaths)
			}
		})
	}
}

func TestHMC444DestinationConflictsPublic(t *testing.T) {
	for _, raw := range []string{
		`{"runtime_target_profile":{"runtime_targets":[]},"runtime_targets":null}`,
		`{"runtime_target_profile":{"runtime_targets":[]},"Runtime_Targets":[]}`,
		`{"runtime_target_profile":{"runtime_targets":[],"runtime_targets":[]},"rationale":"removed during normalization"}`,
		`{"runtime_target_profile":{"runtime_targets":[]},"runtime_question_profile":{"runtime_targets":[]}}`,
	} {
		ctx := &types.BusContext{Mutable: types.NewMutableState("test")}
		res, err := (&EmitAnalysis{}).Execute(ctx, json.RawMessage(raw))
		if err == nil || res.Success || !strings.Contains(res.Summary, "do not overwrite") || strings.Contains(res.Summary, " -> ") {
			t.Errorf("cannot choose between competing values: %v", err)
		}
	}
}

func TestHMC444PlacementOfferAndOwnership(t *testing.T) {
	type payload struct {
		One   struct{} `json:"one"`
		Label string   `json:"label"`
	}
	for _, tc := range []struct {
		name, schema string
		hidden, move bool
	}{
		{"unique", `{"properties":{"one":{"type":"object"},"label":{"type":"string"}}}`, false, true},
		{"omitted", `{"properties":{"one":{"type":"object"}}}`, false, false},
		{"bound", `{"properties":{"one":{"type":"object"},"label":{"type":"string"}}}`, true, false},
		{"ambiguous", `{"properties":{"one":{"type":"object"},"label":{"type":"string"},"other":{"items":{"properties":{"label":{"type":"string"}}}}}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := strictDecodePlacement{schema: json.RawMessage(tc.schema), offered: func(parent, key string) bool { return !tc.hidden || key != "label" }}
			_, r, err := decodeStrictNormalizedToolParams("example", json.RawMessage(`{"one":{"label":"A"}}`), &payload{}, nil, p)
			if err == nil || r == nil || r.Success || strings.Contains(r.Summary, "$.one.label -> $.label") != tc.move {
				t.Errorf("unexpected placement: %v", err)
			}
		})
	}
}

func TestHMC444AnalysisAliasStillOwnsItsRejection(t *testing.T) {
	ctx := &types.BusContext{Mutable: types.NewMutableState("test")}
	res, err := (&EmitAnalysis{}).Execute(ctx, json.RawMessage(`{"requested_files":["test.go"]}`))
	if err == nil || res.Success || res.Repair == nil || res.Repair.Code != "tool_param_misnamed_field" || !strings.Contains(res.Summary, "rename the key") {
		t.Fatalf("lost top-level alias: %v", err)
	}
}

func TestHMC444NestedSubjectOnlyReturnsOnExplicitRetry(t *testing.T) {
	raw, p := mixedRuntimePayload(t, "causal_attribution", false, false)
	raw = "worker; " + raw
	rows := []any{map[string]any{"kind": "thread", "thread": "worker", "source": "user_explicit", "confidence": .95}}
	profile := map[string]any{"declaration": "named_target", "source_quote": "worker", "confidence": .95}
	p["runtime_target_profile"] = profile
	delete(p, "runtime_targets")
	if ok, msg, got := executeMixedRuntime(t, raw, p); ok || got != nil || !strings.Contains(msg, "$.runtime_targets array alongside $.runtime_target_profile") {
		t.Fatalf("target omission must not be repaired by dropping the declaration: %s", msg)
	}
	p["runtime_targets"] = rows
	if ok, msg, got := executeMixedRuntime(t, raw, p); !ok || got == nil || len(got.RuntimeTargets) != 1 || !got.RuntimeTargetProfile.NamedTarget() || got.RuntimeQuestionProfile == nil || got.RuntimeQuestionProfile.Scope != types.RuntimeQuestionScopeCausalDiagnosis {
		t.Fatalf("corrected retry lost the named subject or causal intent: %s", msg)
	}
}
