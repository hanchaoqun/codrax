package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Same capture, query shapes and row-address distinction as §462: one
// complete citation, a prose locator for a second table, and default summaries.
func TestHMC463PublicDisplayManifest(t *testing.T) {
	ctx, results := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory","limit":10}`,
		`{"view":"packet_tcp_handshakes","source":"attached_trace","packet_duration_unit":"ms","limit":64}`,
		`{"view":"packet_tcp_first_byte","source":"attached_trace","limit":64,"packet_duration_unit":"ms"}`,
		`{"source":"attached_trace","view":"packet_inventory"}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes"}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte"}`,
	)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration}
	handshake, reverse := results[4].Observations[0].ID, results[5].Observations[0].ID
	const members = types.RuntimeMeasurementMembers
	// §462 copied a family name, but not the exact observation key.
	// Matching query digest and fragment can narrow the retry, never
	// authorize or silently correct either the selector or a citation.
	mistyped := strings.Replace(reverse, "pcap-tcp-first-byte", "packet-tcp-first-byte", 1)
	rejected, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Observation.", "native_fact_handoff": map[string]any{
		"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{{ObservationID: mistyped, View: members}},
		"interpretation_role":  "independent_analysis", "interpretation": "Observed rows.",
	}})
	bad, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), rejected)
	if err != nil || bad.Success || bad.Repair == nil || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
		t.Fatal("mistyped selector must require a fresh choice")
	}
	if !strings.Contains(bad.Repair.Hint, "exact_digest_fragment_view") || !strings.Contains(bad.Repair.Hint, reverse) || strings.Contains(bad.Repair.Hint, "Copy selected whole objects from these current pairs") {
		t.Error("rejected pair lost exact field-local retry advice")
	}
	all := make([]int, 23)
	for i := range all {
		all[i] = i
	}
	selected := []types.AnswerRuntimeMeasurementReceipt{{ObservationID: handshake, View: members}}
	units := []types.InvestigationInterpretationUnit{
		{Text: "Observed records.", NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: handshake, View: members, RowIndices: all}}},
		{Text: "One exception.", NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: handshake, View: members, RowIndices: []int{6}}}},
		{Text: "Unverified locator.", SupportRefs: []string{reverse + " members row 6"}},
	}
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Measured rows.", "native_fact_handoff": map[string]any{
		"runtime_measurements": selected, "interpretation_role": "independent_analysis", "interpretation_units": units,
	}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatal(err, done.Summary)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	before := string(hmc218CausalProjection(t, ctx))
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	if cited := nativeDisplayCitations(h, c); len(cited) != 1 || len(cited[investigationOfferedView{handshake, members}]) != len(all) {
		t.Fatal("distinct row citation accounting drift")
	}
	changed := h.Clone()
	changed.InterpretationUnits[1].NativeRefs[0].RowIndices[0]++
	if len(nativeDisplayCitations(changed, c)) != 0 {
		t.Fatal("changed row address borrowed a current citation")
	}
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var b strings.Builder
	for _, m := range messages {
		b.WriteString(m.Content)
	}
	msg := b.String()
	if strings.Contains(msg, "default detail table") || !strings.Contains(msg, "A summary does not include") {
		t.Error("generic teaching promises unselected details")
	}
	for _, id := range []string{handshake, reverse, results[1].Observations[0].ID} {
		_, rest, found := strings.Cut(msg, fmt.Sprintf("observation_id=%q view=%q label=", id, members))
		line, _, _ := strings.Cut(rest, "\n")
		if !found || !strings.Contains(line, "final_display=optional") || strings.Contains(line, "cited_rows=") != (id == handshake) ||
			(id == handshake && !strings.Contains(line, "cited_rows=23/23")) {
			t.Errorf("missing or cross-credited display and citation status for %s (found=%t)", id, found)
		}
	}
	for _, explicit := range []bool{false, true} {
		blocks := []types.AnswerBlock{{ID: "facts", Kind: types.BlockSummary, Text: "仅报告观测。"}}
		if explicit {
			blocks = append(blocks, types.AnswerBlock{ID: "detail", Kind: types.BlockTable, RuntimeMeasurement: &selected[0]})
		}
		raw, _ := json.Marshal(map[string]any{"blocks": blocks})
		answer, err := (&tool.EmitAnswerDocument{}).Execute(types.ToolBusContext(ctx, types.AgentFinalizer), raw)
		if err != nil || !answer.Success {
			t.Fatal(err, answer.Summary)
		}
		summaries, details := 0, 0
		for _, block := range ctx.Mutable.AnswerDocumentV2().Blocks {
			r := block.RuntimeMeasurement
			if r == nil {
				continue
			}
			if r.View == types.RuntimeMeasurementSummary {
				summaries++
				continue
			}
			details++
			if !explicit || r.View != members || r.ObservationID != handshake || len(r.BoundTable.Rows) != 23 {
				t.Fatal("inspection or sibling view became a detail table")
			}
		}
		if summaries != 4 || (explicit && details != 1) || (!explicit && details != 0) {
			t.Fatalf("explicit=%v: summaries=%d details=%d", explicit, summaries, details)
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("display navigation changed causal projection")
	}
}
