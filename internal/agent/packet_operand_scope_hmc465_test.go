package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Equal totals in two independent queries do not give them the same meaning.
// Exercise the actual navigation schema and the request after selection.
func TestHMC465PacketOperandScope(t *testing.T) {
	ctx, _ := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes","limit":7}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte","limit":7}`,
	)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOtherObservedValue}
	schema := string(captureExplorerNativeReferenceItems(t, ctx.ShallowClone()))
	var selectors []types.AnswerRuntimeMeasurementReceipt
	var units []types.InvestigationInterpretationUnit
	var limits []string
	for _, table := range types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract.Choices() {
		if table.View == types.RuntimeMeasurementMembers {
			continue
		}
		b, ok := table.NativeSourceTitleBasis()
		if !ok || !b.RequireCitedRows || !table.HasNativeRawFacts() || table.HasNativeMeasurementFacts() {
			t.Fatal("scope changed raw packet authority")
		}
		limits = append(limits, b.ReferenceLimit)
		selectors = append(selectors, types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View})
		units = append(units, types.InvestigationInterpretationUnit{Text: table.Label, NativeRefs: []types.InvestigationNativeRowReference{{ObservationID: table.ObservationID, View: table.View, RowIndices: []int{0}}}})
	}
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Native counts ready.", "native_fact_handoff": map[string]any{"runtime_measurements": selectors, "interpretation_role": "independent_analysis", "interpretation_units": units}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success || len(selectors) != 4 {
		t.Fatal(err, done.Summary, len(selectors))
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var prompt strings.Builder
	for _, m := range messages {
		prompt.WriteString(m.Content)
	}
	for _, limit := range limits {
		if limit == "" || !strings.Contains(schema, limit) || !strings.Contains(prompt.String(), limit) {
			t.Errorf("missing shared operand guidance: %s", limit)
		}
	}
	for _, s := range []string{"解至传输层头 5963 条，仅识别网络协议 138 条，其他解码状态 0 条", "查询保留 64/6101 条，省略 6037 条", "发起方数据组数以首见汇总为准", "握手组数不能代替发起方数据组数"} {
		if !strings.Contains(prompt.String(), s) {
			t.Errorf("missing published scope: %s", s)
		}
	}
	if !strings.Contains(string((&tool.TraceQuery{}).Parameters()), "not all protocols decoded") {
		t.Error("selection schema does not distinguish a complete scan from successful decoding")
	}
}
