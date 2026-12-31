package agent

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func hmc457Partitions(t *testing.T, schema json.RawMessage, id string, n int, want bool) [][]int {
	t.Helper()
	var items struct {
		Branches []struct {
			Properties map[string]struct {
				Enum        []string
				Description string
				Items       struct{ Maximum *int }
			}
		} `json:"oneOf"`
	}
	if err := json.Unmarshal(schema, &items); err != nil {
		t.Fatal(err)
	}
	var lists [][]int
	found := false
	for _, branch := range items.Branches {
		p := branch.Properties
		r := p["row_indices"]
		if !slices.Equal(p["observation_id"].Enum, []string{id}) || !slices.Equal(p["view"].Enum, []string{string(types.RuntimeMeasurementMembers)}) {
			if r.Description != "" {
				t.Fatal("partition copied onto another view")
			}
			continue
		}
		if found || len(p) != 3 || r.Items.Maximum == nil || *r.Items.Maximum != n-1 {
			t.Fatalf("wrong or repeated address: %v", p)
		}
		found = true
		if !want {
			if r.Description != "" {
				t.Errorf("unexpected hint: %s", r.Description)
			}
			continue
		}
		lead, raw, ok := strings.Cut(r.Description, ": ")
		if !ok || !strings.Contains(lead, "interpretation_units") {
			t.Fatalf("no separate-unit guidance for %d retained rows: %q", n, r.Description)
		}
		index := 0
		for _, part := range strings.Split(raw, "; ") {
			var indices []int
			if json.Unmarshal([]byte(part), &indices) != nil || len(indices) != min(32, n-index) || len(indices) == 0 {
				t.Fatalf("invalid row_indices: %s", part)
			}
			for _, v := range indices {
				if v != index {
					t.Fatalf("index %d instead of %d", v, index)
				}
				index++
			}
			lists = append(lists, indices)
		}
		if index != n {
			t.Fatalf("only %d/%d rows covered", index, n)
		}
	}
	if !found {
		t.Fatal("lost current address")
	}
	return lists
}

func TestHMC457WholeRowPartitionsOnlyWithSpareBudget(t *testing.T) {
	for _, n := range []int{32, 33, 64, 65, 512, 513} {
		rows := []explorerNativeRowChoice{
			{table: &types.RuntimeMeasurementTable{ObservationID: "large", View: types.RuntimeMeasurementMembers, Rows: make([][]string, n)}},
			{table: &types.RuntimeMeasurementTable{ObservationID: "later", View: types.RuntimeMeasurementSummary, Rows: [][]string{{"1"}}, RowLabels: []string{"retained label"}}},
		}
		project := func(limit int) json.RawMessage {
			raw := explorerNativeRowItems(map[string]json.RawMessage{}, rows, limit)
			if len(raw) > limit || !strings.Contains(string(raw), "retained label") {
				t.Fatal("lost later address or note under budget")
			}
			return raw
		}
		raw := project(nativePresentationNavigationByteLimit)
		want := n > 32 && n <= 512
		hmc457Partitions(t, raw, "large", n, want)
		if want {
			hmc457Partitions(t, project(len(raw)-1), "large", n, false)
		}
	}
}

func packetRowPartitionContext(t *testing.T, queries ...string) (*types.AgentContext, []types.ToolResult) {
	t.Helper()
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("requires reference PCAP")
	}
	m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, PreviewBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &types.AgentContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentExplorer, Stage: types.StageExplore,
		Mutable: types.NewMutableState("capture"), AttachedTraceMaterial: m, AttachedHitrace: m.Preview(), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{Language: "zh", PerfTrace: &types.PerfBundle{}, RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet}}}}
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	// Replay all three selectors from the failing turn. A schema hint must
	// follow the selected view, not every table under the same source.
	var results []types.ToolResult
	for _, query := range queries {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(query))
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal(err, r.Summary)
		}
		ctx.Mutable.AppendDispatchToolResult(r)
		results = append(results, r)
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	return ctx, results
}

func TestHMC457RealPacketRowPartitions(t *testing.T) {
	ctx, results := packetRowPartitionContext(t,
		`{"view":"packet_inventory","source":"attached_trace","limit":10}`,
		`{"view":"packet_tcp_overlaps","source":"attached_trace","limit":64}`,
		`{"view":"packet_tcp_handshakes","source":"attached_trace","limit":20}`,
	)
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	id := results[1].Observations[0].ID
	lists := hmc457Partitions(t, captureExplorerNativeReferenceItems(t, ctx.ShallowClone()), id, 35, true)
	ref := func(rows []int) types.InvestigationNativeRowReference {
		return types.InvestigationNativeRowReference{ObservationID: id, View: types.RuntimeMeasurementMembers, RowIndices: rows}
	}
	complete := func(units ...types.InvestigationInterpretationUnit) types.ToolResult {
		raw, err := json.Marshal(map[string]any{
			"confidence": "high", "result_kind": "resolved", "reason": "Measured rows.",
			"native_fact_handoff": map[string]any{
				"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{{ObservationID: id, View: types.RuntimeMeasurementMembers}},
				"interpretation_role":  "independent_analysis", "interpretation_units": units,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		result, err := (&tool.EmitInvestigationComplete{}).Execute(bus, raw)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := types.InvestigationInterpretationUnit{Text: "Inspect sequence overlaps in the first set.", NativeRefs: []types.InvestigationNativeRowReference{ref(lists[0])}}
	last := types.InvestigationInterpretationUnit{Text: "Separately check the final set for capture duplicates.", NativeRefs: []types.InvestigationNativeRowReference{ref(lists[1])}}
	for _, refs := range [][]types.InvestigationNativeRowReference{{ref(slices.Concat(lists...))}, {ref(lists[0]), ref(lists[1])}} {
		if complete(types.InvestigationInterpretationUnit{Text: first.Text, NativeRefs: refs}).Success {
			t.Fatal("oversize or repeated pair accepted")
		}
	}
	if done := complete(first, last); !done.Success {
		t.Fatal(done.Summary)
	}
	// Advice is not a hard requirement. The historical 17+18 split is valid.
	all := slices.Concat(lists...)
	first.NativeRefs[0], last.NativeRefs[0] = ref(all[:17]), ref(all[17:])
	if done := complete(first, last); !done.Success {
		t.Fatal(done.Summary)
	}
}
