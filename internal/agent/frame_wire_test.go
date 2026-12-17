package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
)

func TestFrameAnalyzerRetainsExtraTargetsAndCanonicalSchema(t *testing.T) {
	const schema = `{"properties":{"runtime_artifact_scope_profile":{},"runtime_target_profile":{},"runtime_targets":{},"intent":{}},"required":["runtime_artifact_scope_profile","runtime_target_profile","intent"]}`
	tools := []llm.ToolSchema{{Name: "emit_analysis", Parameters: json.RawMessage(schema)}}
	got := frameAnalysisSchemas(tools, []string{"runtime_artifact_scope_profile"})
	if string(tools[0].Parameters) != schema || strings.Contains(string(got[0].Parameters), "runtime_artifact_scope_profile") ||
		!strings.Contains(string(got[0].Parameters), `"required":["runtime_target_profile","intent"]`) || !strings.Contains(string(got[0].Parameters), "runtime_targets") {
		t.Fatalf("pair projection changed extra targets or canonical schema: %s", got[0].Parameters)
	}
}

func TestFrameSupportKeysDoNotSelectMeasurements(t *testing.T) {
	raw := json.RawMessage(`{"native_fact_handoff":{"interpretation_units":[{"text":"m1","support_refs":["m1","file:10-15","m2"]}]}}`)
	got := string(expandFrameMeasurementRefs(raw, map[string]string{"m1": "trace:123|state"}))
	if !strings.Contains(got, `"support_refs":["trace:123","file:10-15","m2"]`) || !strings.Contains(got, `"text":"m1"`) || strings.Contains(got, "measurement_refs") {
		t.Fatalf("unexpected expanded handoff: %s", got)
	}
}
