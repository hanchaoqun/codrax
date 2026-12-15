package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC398AutomaticPacketTables(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("requires reference PCAP")
	}
	m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, PreviewBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	rm := types.RequestModel{Language: "zh", PerfTrace: &types.PerfBundle{}, RuntimeQuestionProfile: &types.RuntimeQuestionProfile{
		Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration}}}
	ctx := &types.AgentContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
		Mutable: types.NewMutableState("capture"), AttachedTraceMaterial: m, AttachedHitrace: m.Preview(), AnalysisIR: &types.AnalysisIR{RequestModel: rm}}
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	var results []types.ToolResult
	for _, query := range []string{`{"view":"packet_inventory","source":"attached_trace"}`, `{"view":"packet_flows","source":"attached_trace","packet_target_ip":"192.0.2.253"}`} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(query))
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal("missing capture result", err)
		}
		ctx.Mutable.AppendDispatchToolResult(r)
		results = append(results, r)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	if len(contract.Offer()) != 4 || len(types.RuntimeNativeFactDisplaySelections(&rm, contract)) != 2 {
		t.Fatal("expected both default summaries and two optional inventory views")
	}
	for _, table := range contract.Offer() {
		checkAutomatic398(t, msg, table.ObservationID, table.View, table.View == types.RuntimeMeasurementSummary)
	}
	if !strings.Contains(msg, "different units") || !strings.Contains(msg, "independent comparison") {
		t.Error("missing mixed-unit and independent comparison guidance")
	}
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = nil
	if strings.Contains(renderAnswerDocRuntimeMeasurementChoices(ctx), "final_display=automatic") {
		t.Fatal("a producer preference alone cannot activate automatic display")
	}
}

func checkAutomatic398(t *testing.T, msg, id string, view types.RuntimeMeasurementView, want bool) {
	t.Helper()
	key := fmt.Sprintf("observation_id=%q view=%q label=", id, view)
	_, tail, found := strings.Cut(msg, key)
	line, _, _ := strings.Cut(tail, "\n")
	if !found || strings.Contains(line, "final_display=automatic") != want {
		t.Errorf("view %s: listed=%v, want automatic=%v", view, found, want)
	}
}

func TestHMC398AutomaticAcceptedLayoutIsNotInvestigation(t *testing.T) {
	ctx := resourcePageContextHMC257(t)
	choices := tool.NativeFactAnswerDisplayChoices(types.ToolBusContext(ctx, types.AgentExplorer))
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	defaults := types.RuntimeNativeFactDisplaySelections(&ctx.AnalysisIR.RequestModel, c)
	isDefault := func(r types.AnswerRuntimeMeasurementReceipt) bool {
		for _, d := range defaults {
			if d.ObservationID == r.ObservationID && d.View == r.View {
				return true
			}
		}
		return false
	}
	var candidates []types.AnswerRuntimeMeasurementReceipt
	for _, r := range choices {
		if !isDefault(r) {
			candidates = append(candidates, r)
		}
	}
	if len(candidates) < 2 {
		t.Fatal("need two independently addressable optional views")
	}
	for _, n := range []int{1, 0} {
		acceptNativeDisplayHMC258(t, ctx, candidates[:2], candidates[:n])
		msg := renderAnswerDocRuntimeMeasurementChoices(ctx)
		for i, r := range candidates[:2] {
			checkAutomatic398(t, msg, r.ObservationID, r.View, i < n)
		}
	}
}
