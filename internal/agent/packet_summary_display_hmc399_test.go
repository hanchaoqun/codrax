package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC399PacketSummaryDisplay(t *testing.T) {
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
	var selectors []types.AnswerRuntimeMeasurementReceipt
	for _, query := range []string{
		`{"source":"attached_trace","view":"packet_flows","packet_target_ip":"192.0.2.253","limit":32}`,
		`{"source":"attached_trace","view":"packet_flows","packet_target_ip":"192.0.2.253","limit":10}`,
		`{"source":"attached_trace","view":"packet_flows","packet_target_ip":"192.0.2.253","limit":20}`,
		`{"source":"attached_trace","view":"packet_flows","packet_target_ip":"192.0.2.254","limit":10}`,
		`{"source":"attached_trace","view":"packet_inventory","limit":40}`,
		`{"source":"attached_trace","view":"packet_inventory","limit":5}`,
	} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(query))
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil {
			t.Fatal("missing isolated packet query result", err)
		}
		ctx.Mutable.AppendDispatchToolResult(r)
		results = append(results, r)
		selectors = append(selectors, types.AnswerRuntimeMeasurementReceipt{ObservationID: r.Observations[0].ID, View: types.RuntimeMeasurementSummary})
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	seen := map[string]bool{}
	var keys []string
	for i, sel := range selectors {
		if seen[sel.ObservationID] || !types.BindRuntimeMeasurementReceipt(&sel, c) || !sel.BoundTable.HasNativeRawFacts() || sel.BoundTable.HasNativeMeasurementFacts() {
			t.Fatalf("query %d lost its own raw-only selector", i)
		}
		seen[sel.ObservationID] = true
		keys = append(keys, types.RuntimeMeasurementDisplayKey(sel, c))
	}
	if keys[0] == keys[3] || keys[4] == keys[5] {
		t.Fatal("different target or inventory preview notes collapsed")
	}
	if keys[0] != keys[1] || keys[0] != keys[2] || len(types.RuntimeNativeFactDisplaySelections(&rm, c)) != 4 {
		t.Error("identical target misses with independent limits should share one automatic summary")
	}
	// Position a later witness. It must cover the default, not change the
	// answer's selector or suppress other automatic coverage.
	raw, _ := json.Marshal(map[string]any{"blocks": []types.AnswerBlock{
		{ID: "conclusion", Kind: types.BlockSummary, Text: "本次仅报告抓包文件内的直接观测。"},
		{ID: "positioned", Kind: types.BlockTable, RuntimeMeasurement: &selectors[2]},
	}})
	emit, err := (&tool.EmitAnswerDocument{}).Execute(types.ToolBusContext(ctx, types.AgentFinalizer), raw)
	if err != nil || !emit.Success {
		t.Fatal("packet answer failed", err)
	}
	counts := map[string]int{}
	for _, b := range ctx.Mutable.AnswerDocumentV2().Blocks {
		if r := b.RuntimeMeasurement; r != nil {
			counts[r.ObservationID]++
		}
	}
	for i, sel := range selectors {
		want := 1
		if i < 2 {
			want = 0
		}
		if n := counts[sel.ObservationID]; n != want {
			t.Errorf("summary %d displayed %d times, want %d", i, n, want)
		}
	}
}

func TestHMC399PacketSummaryDisplayWitness(t *testing.T) {
	original := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if original == "" {
		t.Skip("requires reference PCAP")
	}
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "capture.pcap")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := &types.AgentContext{RepoRoot: root, WorkDir: t.TempDir(), Mutable: types.NewMutableState("capture")}
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	query := func(limit int, attached bool) types.ToolResult {
		t.Helper()
		m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, PreviewBytes: 1024})
		if err != nil {
			t.Fatal(err)
		}
		ctx.AttachedTraceMaterial, ctx.AttachedHitrace = m, m.Preview()
		args := map[string]any{"source": "attached_trace", "view": "packet_flows", "packet_target_ip": "192.0.2.253", "limit": limit}
		if !attached {
			args["source"], args["path"] = "path", path
		}
		raw, _ := json.Marshal(args)
		r, err := reg.Execute(types.ToolBusContext(ctx, types.AgentExplorer), "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal("packet query unavailable", err)
		}
		return r
	}
	check := func(name string, a, b types.ToolResult, same bool) {
		t.Helper()
		input := types.ObservationLedgerInputFromBusContext(types.ToolBusContext(ctx, types.AgentFinalizer), 0)
		input.ToolResults = []types.ToolResult{a, b}
		c := types.BuildRuntimeMeasurementContract(input)
		if len(c.Choices()) != 2 {
			t.Fatalf("%s: reissued selectors no longer independent", name)
		}
		key := func(r types.ToolResult) string {
			return types.RuntimeMeasurementDisplayKey(types.AnswerRuntimeMeasurementReceipt{ObservationID: r.Observations[0].ID, View: types.RuntimeMeasurementSummary}, c)
		}
		if (key(a) == key(b)) != same {
			t.Errorf("%s: expected shared display=%v", name, same)
		}
	}
	first, second := query(10, true), query(20, false)
	check("attached and path", first, second, true)
	lost := second
	lost.TraceQueryWindowReplay = types.TraceQueryWindowReplayRef{}
	check("missing prepared source", first, lost, false)
	restored := second
	restored.Observations = nil
	wire, err := json.Marshal(second.Observations)
	if err != nil || json.Unmarshal(wire, &restored.Observations) != nil {
		t.Fatal("observation round trip failed")
	}
	check("missing private record seal", first, restored, false)
	// Replace only the test copy. Even byte-identical contents and a fresh
	// replay supplied alongside an earlier record cannot rebind that record.
	next := filepath.Join(root, "next.pcap")
	if err := os.WriteFile(next, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
	fresh := query(32, true)
	check("replaced capture", first, fresh, false)
	first.TraceQueryWindowReplay = fresh.TraceQueryWindowReplay
	check("borrowed current source", first, fresh, false)
}
