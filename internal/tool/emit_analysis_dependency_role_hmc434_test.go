package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC434DependencyRoleSchema(t *testing.T) {
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal((&EmitAnalysis{}).Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	dim := schema.Properties["requested_answer_dimensions"].(map[string]any)["properties"].(map[string]any)
	item := dim["dimensions"].(map[string]any)["items"].(map[string]any)
	role := item["properties"].(map[string]any)["role"].(map[string]any)["description"].(string)
	scope := schema.Properties["runtime_question_profile"].(map[string]any)["description"].(string)
	if strings.Count(role, skill.AnalysisRuntimeDimensionSchemaTeaching) != 1 ||
		strings.Count(role, "the dependency responsible for a delay") != 1 ||
		strings.Count(scope, skill.AnalysisRuntimeMixedCausalVerdictTeaching) != 1 ||
		strings.Count(scope, skill.AnalysisRuntimeConflictingClassifierRepairTeaching) != 1 {
		t.Fatal("the published role and scope fields must retain the dependency distinction and repair contract")
	}
}

// The model supplies the roles. The public tool must preserve separate
// obligations after a scope/fact-family retry, not classify the raw wording.
func TestHMC434DependencyRoleRepair(t *testing.T) {
	for _, question := range []struct{ lang, path, verdict, cause string }{
		{"en", "Show the wakeup path", "Assess whether the background write delayed the request", "Determine which dependency actually held up the response"},
		{"zh", "按顺序列出唤醒路径", "判断后台写入是否影响请求", "找出究竟是哪条依赖拖慢了响应"},
	} {
		for _, tc := range []struct {
			name        string
			path, cause bool
		}{
			{"path_and_verdict", true, false},
			{"verdict_and_cause", false, true},
			{"path_and_verdict_and_cause", true, true},
		} {
			t.Run(question.lang+"/"+tc.name, func(t *testing.T) {
				_, payload := mixedRuntimePayload(t, "relation_path", false, false)
				var quotes, roles []string
				if tc.path {
					quotes = append(quotes, question.path)
					roles = append(roles, "relation_path")
				}
				quotes = append(quotes, question.verdict)
				roles = append(roles, "target_effect_verdict")
				if tc.cause {
					quotes = append(quotes, question.cause)
					roles = append(roles, "causal_attribution")
				}
				raw := strings.Join(quotes, "; ")
				rows := make([]any, len(roles))
				for i, role := range roles {
					rows[i] = map[string]any{"index": i + 1, "label": quotes[i], "role": role, "source_quote": quotes[i], "required": true}
				}
				payload["requested_answer_dimensions"].(map[string]any)["dimensions"] = rows
				payload["runtime_artifact_scope_profile"].(map[string]any)["source_quote"] = raw
				profile := payload["runtime_question_profile"].(map[string]any)
				profile["source_quote"] = raw
				profile["fact_families"] = []string{"direct_waker", "io_latency"}
				ok, summary, rejected := executeMixedRuntime(t, raw, payload)
				want, other := "bounded_effect_verdict_canonical_field_target=", "causal_diagnosis_canonical_field_target="
				if tc.cause {
					want, other = other, want
				}
				if ok || !strings.Contains(summary, want) || strings.Contains(summary, other) ||
					rejected != nil && rejected.RuntimeQuestionProfile != nil {
					t.Fatalf("wrong repair authority: %s", summary)
				}
				if tc.cause {
					delete(profile, "fact_families")
				} else {
					profile["scope"] = "bounded_effect_verdict"
				}
				ok, summary, rm := executeMixedRuntime(t, raw, payload)
				if !ok || rm == nil || rm.RuntimeQuestionProfile == nil || !rm.RequestedAnswerDimensions.Active() {
					t.Fatalf("coherent repair did not converge: %s", summary)
				}
				decided, allowed := types.RuntimeTraceReportShapeAuthority(rm)
				got := rm.RequestedAnswerDimensions.Dimensions
				if !decided || allowed != tc.cause || rm.RequestedAnswerDimensions.RequiresRuntimeCausalDiagnosis() != tc.cause ||
					rm.RuntimeQuestionProfile.BoundedEffectVerdict() == tc.cause || len(got) != len(roles) {
					t.Fatalf("wrong report breadth: %+v %+v", rm.RuntimeQuestionProfile, got)
				}
				for i, d := range got {
					if !d.Required || d.Index != i+1 || string(d.Role) != roles[i] || d.SourceQuote != quotes[i] {
						t.Fatalf("changed user dimension %d: %+v", i+1, d)
					}
				}
			})
		}
	}
}
