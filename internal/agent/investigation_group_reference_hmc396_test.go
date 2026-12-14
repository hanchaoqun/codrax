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

func TestHMC396SameSourceFourUnits(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("requires reference PCAP")
	}
	m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, PreviewBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &types.AgentContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
		Mutable: types.NewMutableState("DNS timing"), AttachedTraceMaterial: m, AttachedHitrace: m.Preview(), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{Language: "zh", PerfTrace: &types.PerfBundle{}}}}
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	r, err := reg.Execute(bus, "trace_query", json.RawMessage(`{"view":"packet_dns","source":"attached_trace"}`))
	if err != nil || !r.Success || len(r.Observations) != 1 {
		t.Fatal("DNS query failed", err)
	}
	ctx.Mutable.AppendDispatchToolResult(r)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
	var selectors []types.AnswerRuntimeMeasurementReceipt
	var units []types.InvestigationInterpretationUnit
	// Match the observed byte lengths and row coordinates; no saved model text.
	for i, n := range []int{452, 491, 491, 218} {
		unit := types.InvestigationInterpretationUnit{Text: strings.Repeat(string(rune('a'+i)), n)}
		if i < 3 {
			view := []types.RuntimeMeasurementView{types.RuntimeMeasurementSummary, types.RuntimeMeasurementDistribution, types.RuntimeMeasurementMembers}[i]
			id := r.Observations[0].ID
			selectors = append(selectors, types.AnswerRuntimeMeasurementReceipt{ObservationID: id, View: view})
			unit.NativeRefs = []types.InvestigationNativeRowReference{{ObservationID: id, View: view, RowIndices: [][]int{{0}, {3}, {0, 1}}[i]}}
		}
		units = append(units, unit)
	}
	raw, _ := json.Marshal(map[string]any{"confidence": "high", "result_kind": "resolved", "reason": "Native facts ready.", "native_fact_handoff": map[string]any{"runtime_measurements": selectors, "interpretation_role": "independent_analysis", "interpretation_units": units}})
	done, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !done.Success {
		t.Fatalf("completion failed %v %s", err, done.Summary)
	}
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	checkHMC396ReferenceIndex(t, msg, units)
	if !strings.Contains(msg, `["P95","226","215","4085","4093","31.360"]`) || !strings.Contains(msg, `["未见回复","6091"`) || !strings.Contains(msg, `["未见回复","6094"`) {
		t.Fatal("missing source rows in actual request")
	}
}

// Read back the exact addresses as supplied to the finalizer. A copy of a
// claim elsewhere (e.g. in a summary) cannot satisfy this check.
func checkHMC396ReferenceIndex(t *testing.T, msg string, units []types.InvestigationInterpretationUnit) [][]investigationGroupOwnership {
	t.Helper()
	_, tail, found := strings.Cut(msg, "causes. observation_ids=")
	ids, tail, _ := strings.Cut(tail, "\n\n")
	body, _, _ := strings.Cut(tail, "\n")
	var sources []string
	var parts [][]json.RawMessage
	if !found || json.Unmarshal([]byte(ids), &sources) != nil || json.Unmarshal([]byte(body), &parts) != nil || len(parts) != len(units) || len(body) > 1800 {
		t.Fatalf("missing or incomplete row references: %d of %d units, %d bytes", len(parts), len(units), len(body))
	}
	t.Logf("charged unit payload: %d bytes, %d units", len(body), len(parts))
	var groups [][]investigationGroupOwnership
	check := func(raw json.RawMessage, want any) {
		t.Helper()
		b, _ := json.Marshal(want)
		if string(raw) != string(b) {
			t.Fatalf("wrong binding: %s want %s", raw, b)
		}
	}
	for i, u := range units {
		fields := parts[i]
		var refs [][]json.RawMessage
		if len(fields) < 3 || json.Unmarshal(fields[1], &refs) != nil || len(refs) != len(u.NativeRefs) {
			t.Fatal("missing reference list")
		}
		check(fields[0], i)
		check(fields[2], u.Text)
		if len(u.Boundaries) > 0 || len(u.SupportRefs) > 0 {
			if len(fields) != 5 {
				t.Fatal("missing boundaries")
			}
			check(fields[3], u.Boundaries)
			check(fields[4], u.SupportRefs)
		}
		owned := make([]investigationGroupOwnership, len(refs))
		for j, r := range u.NativeRefs {
			if len(refs[j]) < 3 {
				t.Fatal("incomplete address")
			}
			source := slices.Index(sources, r.ObservationID)
			if source < 0 {
				t.Fatal("unlisted observation")
			}
			check(refs[j][0], source)
			check(refs[j][1], r.View)
			check(refs[j][2], r.RowIndices)
			if len(refs[j]) == 4 && json.Unmarshal(refs[j][3], &owned[j]) != nil {
				t.Fatal("bad owner")
			}
		}
		groups = append(groups, owned)
	}
	return groups
}

func TestHMC396GroupCoordinates(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
		before := string(hmc218CausalProjection(t, ctx))
		sel, refs := hmc364RefsFor(t, ctx, "io_inflight", types.RuntimeMeasurementMembers)
		sel, refs = sel[:2], refs[:2]
		for _, v := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
			s, r := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, v)
			r[0].RowIndices = []int{1, 0}
			if v == types.RuntimeMeasurementDistribution {
				r[0].RowIndices = []int{4, 0}
			}
			sel, refs = append(sel, s[0]), append(refs, r[0])
		}
		if reverse {
			slices.Reverse(refs)
		}
		unit := types.InvestigationInterpretationUnit{Text: "Compare the two groups.", NativeRefs: refs, Boundaries: []string{"Keep the subtotal separate."}, SupportRefs: []string{"independent clue"}}
		h := hmc364CompleteUnit(t, ctx, sel, unit)
		c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
		contexts := investigationNativeReferenceContexts(h, c)[0]
		msg := dependencyObservationMessages(t, ctx.ShallowClone())
		delivered := checkHMC396ReferenceIndex(t, msg, []types.InvestigationInterpretationUnit{unit})[0]
		if reverse {
			slices.Reverse(contexts)
			slices.Reverse(delivered)
		}
		p := &answerDocNativePresentationReceipt{}
		renderAnswerDocRuntimeMeasurementChoices(ctx, p)
		for i, ref := range sel {
			if !types.BindRuntimeMeasurementReceipt(&ref, c) {
				t.Fatal("missing source")
			}
			if !p.measurementViews[nativeFactHandoffViewKey(*ref.BoundTable)] {
				t.Fatalf("missing actual publication %d", i)
			}
			if i == 3 {
				detached := types.RuntimeMeasurementTable{}
				raw, _ := json.Marshal(ref.BoundTable)
				if json.Unmarshal(raw, &detached) != nil || p.measurementViews[nativeFactHandoffViewKey(detached)] {
					t.Fatal("detached table inherited a source publication")
				}
				for _, rowsComplete := range []bool{true, false} {
					incomplete := cloneNativePresentationReceipt(p)
					incomplete.observeMeasurementViewDetails(*ref.BoundTable, rowsComplete, !rowsComplete)
					got := answerDocSeparatedNativeFactHandoff(ctx, incomplete)
					if got.nativeViewsComplete() || strings.Contains(got.text, unit.Text) || !strings.Contains(got.text, "0 of 1 declared units shown whole") {
						t.Fatal("incomplete rows or missing notes certified a cross-table comparison")
					}
				}
				altered := ref.BoundTable.Clone()
				altered.Grouping.DetailRows--
				if altered.HasNativeMeasurementFacts() || !ref.BoundTable.HasNativeMeasurementFacts() {
					t.Fatal("changed group roles kept evidence authority or mutated original")
				}
			}
		}
		if len(contexts) != 4 {
			t.Fatal("lost current reference")
		}
		for i, context := range contexts {
			coord := delivered[i]
			switch i {
			case 0, 1:
				if len(context.Rows) != 1 || len(context.Rows[0]) != 9 || !slices.Equal(context.Rows[0][2:4], [][]string{{"3", "11"}, {"4", "22"}}[i]) || !slices.Equal(context.Rows[0][7:], [][]string{{"4", "6"}, {"10", "10"}}[i]) {
					t.Errorf("wrong lines or clipped/full residence: %v", context.Rows)
				}
				if coord.ParentGroup["device"] != "8,0" || coord.ParentGroup["operation"] != "R" || coord.ParentGroup["endpoint_family"] != []string{"block_rq", "block_bio"}[i] {
					t.Errorf("member[%d] wrong parent: %v", i, coord.ParentGroup)
				}
			case 2, 3:
				g := coord.RowGroups
				if len(g) != 2 || g[1].Role != "detail" || g[1].By["endpoint_family"] != "block_rq" || g[0].Role != []string{"detail", "subtotal"}[i-2] || g[0].By["endpoint_family"] != []string{"block_bio", "block_rq"}[i-2] || g[0].By["operation"] != []string{"R", ""}[i-2] {
					t.Errorf("misplaced detail/subtotal in %d: %v", i, g)
				}
			}
		}
		if before != string(hmc218CausalProjection(t, ctx)) {
			t.Fatal("changed trace causal projection")
		}
	}
}
