package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

func TestFrameBundleChoiceRosterAcrossQueries(t *testing.T) {
	const a = "trace_query:publication-abcd#cost"
	const b = "trace_query:publication-efgh#cost"
	const choices = `{"items":{"enum":[{"observation_id":"` + a + `","view":"summary"},{"observation_id":"` + b + `","view":"summary"},{"observation_id":"` + b + `","view":"members"}]}}`
	const raw = `{"properties":{"native_fact_handoff":{"properties":{"measurement_refs":{"items":{"enum":["` + a + `|summary","` + b + `|summary"]}},"answer_display":` + choices + `}},"runtime_measurement_member_sets":` + choices + `}}`
	tools := []llm.ToolSchema{{Name: explorerCompletionToolName, Parameters: json.RawMessage(raw)}}
	wire, keys := frameMeasurementChoices(tools, true)
	s := string(wire[0].Parameters)
	if !strings.Contains(s, "m1 = P1#cost|summary") || !strings.Contains(s, "m2 = P2#cost|summary") || strings.Count(s, `"enum":["m2"]`) != 2 || strings.Count(s, b) != 2 || string(tools[0].Parameters) != raw {
		t.Fatal(s)
	}
	const draft = `{"native_fact_handoff":{"answer_display":[{"observation_id":"m2","view":"summary"},{"observation_id":"m2","view":"members"}]},"runtime_measurement_member_sets":[{"observation_id":"m1","view":"summary"}]}`
	got := string(expandFrameMeasurementRefs(json.RawMessage(draft), keys))
	if !strings.Contains(got, `"observation_id":"`+a+`"`) || !strings.Contains(got, `"observation_id":"`+b+`"`) || !strings.Contains(got, `"observation_id":"m2","view":"members"`) {
		t.Fatal(got)
	}
}

func TestFrameScopedReadPreservesEvidenceAndOrder(t *testing.T) {
	r := &frameEvidenceReview{limit: 1024}
	r.deferDetail("families", "same-thread family A\n")
	r.deferDetail("members", "selector A rows\n")
	r.deferDetail("segments", "account B seconds\n")
	r.deferDetail("members", "selector B rows\n")
	r.deferDetail("relations", "unresolved link\n")
	schema := r.readSchema()
	if strings.Count(string(schema.Parameters), `"members"`) != 1 {
		t.Fatal(string(schema.Parameters))
	}
	call := llm.ToolCall{Params: json.RawMessage(`{"groups":["segments","members","segments"]}`)}
	if s := r.read(&call); s != "selector A rows\naccount B seconds\nselector B rows\n" {
		t.Fatal(s)
	}
	if strings.Contains(string(r.readSchema().Parameters), `"members"`) {
		t.Fatal("offered already delivered detail")
	}
	if s := r.read(&llm.ToolCall{Params: json.RawMessage(`{}`)}); s != "same-thread family A\nunresolved link\n" || len(r.details) > 0 {
		t.Fatal(s)
	}
}

func TestFrameReviewCombinesVerifiedTextAndExplicitClaims(t *testing.T) {
	const payload = `{"blocks":[{"kind":"summary","surface_role":"principal","id":"lead","text":"A measured lead.","trace_causal_claim_caliber":"bounded_window_candidate","claim_uses":"frame"},{"id":"wait","title":"Wait","kind":"section","text":{"investigation_unit":2},"claim_uses":"frame_with_limit"}],"trace_root_causes":{"schema_version":2,"root_causes":[]}}`
	call := llm.ToolCall{Params: json.RawMessage(payload)}
	expandFrameAnswer(&call, map[int]string{2: "Observed a wakeup. No proof of ownership."}, true)
	var got struct {
		Blocks []struct {
			Text   string
			Claims []struct {
				Form  string `json:"claim_form"`
				Facet string `json:"facet_id"`
			} `json:"claim_uses"`
			Facets  []string `json:"facet_ids"`
			Caliber string   `json:"trace_causal_claim_caliber"`
		}
	}
	if json.Unmarshal(call.Params, &got) != nil || len(got.Blocks) != 2 || got.Blocks[1].Text != "Observed a wakeup. No proof of ownership." || got.Blocks[0].Caliber != "bounded_window_candidate" || len(got.Blocks[1].Facets) != 2 || got.Blocks[1].Facets[1] != "uncertainty_boundary" {
		t.Fatal(string(call.Params))
	}
	for _, b := range got.Blocks {
		if len(b.Claims) != 1 || b.Claims[0].Form != "external_observation" || b.Claims[0].Facet != "observed_artifact_fact" {
			t.Fatal(b)
		}
	}
	for _, wrong := range []string{
		strings.Replace(payload, `"kind":"section"`, `"kind":"table"`, 1),
		strings.Replace(payload, `"kind":"section"`, `"kind":"section","facet_ids":["other"]`, 1),
		strings.Replace(payload, `"kind":"section"`, `"kind":"section","runtime_measurement":{}`, 1),
		strings.Replace(payload, `"investigation_unit":2`, `"investigation_unit":9`, 1),
	} {
		c := llm.ToolCall{Params: json.RawMessage(wrong)}
		expandFrameAnswer(&c, map[int]string{2: "A"}, true)
		if c.ParamSchemaValidationError == "" || string(c.Params) != wrong {
			t.Fatal(string(c.Params))
		}
	}
	other := llm.ToolCall{Params: json.RawMessage(`{"blocks":[{"kind":"section","claim_uses":"frame","text":"other"}]}`)}
	expandFrameAnswer(&other, nil, false)
	if strings.Contains(string(other.Params), "external_observation") {
		t.Fatal("invented a claim outside the frame offer")
	}
}
