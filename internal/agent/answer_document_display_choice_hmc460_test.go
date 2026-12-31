package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC460CurrentDisplayChoice(t *testing.T) {
	const millis = `{"view":"packet_tcp_overlaps","source":"attached_trace","limit":64}`
	const micros = `{"view":"packet_tcp_overlaps","source":"attached_trace","limit":64,"packet_duration_unit":"us"}`
	for _, tc := range []struct {
		name     string
		queries  []string
		selected int
	}{
		{"newer", []string{millis, micros}, 1},
		{"older", []string{micros, millis}, 0},
		{"default", []string{micros, millis}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, results := packetRowPartitionContext(t, tc.queries...)
			id := results[tc.selected].Observations[0].ID
			other := results[1-tc.selected].Observations[0].ID
			const marker = "investigation_choice"
			if strings.Contains(renderAnswerDocRuntimeMeasurementChoices(ctx), marker) {
				t.Fatal("mere query order acquired investigation status")
			}
			r := types.AnswerRuntimeMeasurementReceipt{ObservationID: id, View: types.RuntimeMeasurementMembers}
			units := []types.InvestigationInterpretationUnit{{
				Text:       "Capture intervals are not delivery times.",
				NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: id, View: types.RuntimeMeasurementMembers, RowIndices: []int{0}}},
			}}
			raw, err := json.Marshal(map[string]any{
				"confidence": "high", "result_kind": "resolved", "reason": "Measured rows.",
				"native_fact_handoff": map[string]any{
					"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{r},
					"interpretation_role":  "independent_analysis", "interpretation_units": units,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
			if err != nil || !done.Success {
				t.Fatal(err, done.Summary)
			}
			ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
			before := string(hmc218CausalProjection(t, ctx))
			messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
			var prompt strings.Builder
			for _, m := range messages {
				prompt.WriteString(m.Content)
			}
			marked, kept := 0, 0
			for _, l := range strings.Split(prompt.String(), "\n") {
				if !strings.HasPrefix(l, "- observation_id=") || !strings.Contains(l, `view="members"`) {
					continue
				}
				if strings.Contains(l, other) || strings.Contains(l, id) {
					kept++
				}
				if strings.Contains(l, marker) {
					marked++
					if !strings.Contains(l, id) || strings.Contains(l, other) {
						t.Fatal("wrong selector marked")
					}
				}
			}
			if kept != 2 || marked != 1 || !strings.Contains(prompt.String(), "两包间隔 (µs)") || !strings.Contains(prompt.String(), "两包间隔 (ms)") {
				t.Fatalf("selectors=%d marked=%d; keep both and identify the investigated one", kept, marked)
			}
			if string(hmc218CausalProjection(t, ctx)) != before {
				t.Fatal("changed causal projection")
			}
		})
	}
}
