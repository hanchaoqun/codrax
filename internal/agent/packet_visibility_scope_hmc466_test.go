package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The original six selectors carry a legacy, unsplit interpretation.
// Publication limits must still reach composition via the native tables.
func TestHMC466PacketVisibleInRequest(t *testing.T) {
	args := sealedInvestigationArgs(t, "CODRAX_HMC466_PCAP_LOG", "60d0619c0e60d00153a9f8a5e7639ee13e7e8e39ff78233a537d387469919816")
	ctx, _ := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory"}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes"}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte"}`,
		`{"source":"attached_trace","view":"packet_flows","limit":64}`,
		`{"source":"attached_trace","view":"packet_inventory","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_throughput","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_overlaps","limit":64}`,
	)
	ctx.AnalysisIR.RequestModel.Predicates.HasPerMemberTable = true
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime, types.RuntimeQuestionFactOtherObservedValue}
	schema := string(captureExplorerNativeReferenceItems(t, ctx.ShallowClone()))
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	bus.PipelineStage = types.StageExplore
	done, err := (&tool.EmitInvestigationComplete{}).Execute(bus, args)
	if err != nil || !done.Success {
		t.Fatal("original completion failed", err)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, c)
	if !ok || len(bound) != 6 || len(investigationFactSources(ctx, bound)) != 0 {
		t.Fatal("lost original view or acquired measurement authority")
	}
	for _, s := range []string{"complete capture", "absent", "cutoff", "observed range"} {
		if !strings.Contains(schema, s) || !strings.Contains(string((&tool.TraceQuery{}).Parameters()), s) {
			t.Errorf("selection and citation missing shared limit: %s", s)
		}
	}
	before := string(hmc218CausalProjection(t, ctx))
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var prompt strings.Builder
	for _, m := range messages {
		prompt.WriteString(m.Content)
	}
	for _, want := range []string{"不证明采集完整", "未解码不代表内容不存在", "极差 22.236 ms", "极差 26.431 ms", "SYN 2194，截止包 2553", "SYN 4218，截止包 4686", "不能解释缺测原因"} {
		if !strings.Contains(prompt.String(), want) {
			t.Errorf("missing native observation scope in final request: %s", want)
		}
	}
	if string(hmc218CausalProjection(t, ctx)) != before {
		t.Fatal("closure notes changed causal projection")
	}
}
