package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	toolpkg "github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 T1/T2 public pins. The fixture is the HMC302 capture queried by three
// calls of one window (window_stats, wakeup_chain, root_cause_rank): each
// call publishes the runnable scheduler-concurrency tables, one typed
// window-table identity witnessed three times.

// t12Witnesses returns, per witnessing call in results order, the selectors
// of the tables whose observation id ends with suffix.
func t12Witnesses(t *testing.T, contract *types.RuntimeMeasurementContract, suffix string, view types.RuntimeMeasurementView) []types.RuntimeMeasurementTable {
	t.Helper()
	var out []types.RuntimeMeasurementTable
	for _, table := range contract.Choices() {
		if table.View == view && strings.HasSuffix(table.ObservationID, suffix) {
			out = append(out, table)
		}
	}
	return out
}

// t12FinalizerRequest returns the actual finalizer request (messages and tool
// schemas) of one dispatch.
func t12FinalizerRequest(t *testing.T, ctx *types.AgentContext) (string, []llm.ToolSchema) {
	t.Helper()
	reg := toolpkg.NewRegistry()
	reg.Register(&toolpkg.EmitAnswerDocument{})
	reg.Register(&toolpkg.EmitAnswerDocumentPatch{})
	capture := &traceTeachingCaptureLLM{stop: errors.New("captured finalizer request")}
	agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: reg, MaxIterations: 1})
	if _, err := agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill")); !errors.Is(err, capture.stop) || capture.calls != 1 {
		t.Fatalf("expected one actual finalizer request: calls=%d err=%v", capture.calls, err)
	}
	var b strings.Builder
	for _, message := range capture.messages {
		b.WriteString(message.Content)
		b.WriteByte('\n')
	}
	return b.String(), capture.tools
}

func t12SelectorText(id string, view types.RuntimeMeasurementView) string {
	return fmt.Sprintf("observation_id=%q view=%q", id, view)
}

// Witnesses of one identity list one selector: the first witness's. The later
// witnesses' own selectors are not offered by the answer schema, still bind
// their complete original tables, and both schema checks of an answer
// argument (the recovered-JSON path and the repaired-subtree path) read them
// as the offered selector.
func TestHMC302PublicWitnessesOfOneIdentityListOneSelector(t *testing.T) {
	ctx, results := hmc302MeasurementContext(t)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	contract := view.RuntimeMeasurementContract
	witnesses := t12Witnesses(t, contract, "#scheduler_concurrency:1", types.RuntimeMeasurementMembers)
	identities := hmc302RecordIdentities(results)
	if len(witnesses) != 3 {
		t.Fatalf("fixture: three witnessing calls, got %d", len(witnesses))
	}
	for _, w := range witnesses {
		if identities[w.ObservationID] == "" || identities[w.ObservationID] != identities[witnesses[0].ObservationID] || !reflect.DeepEqual(w.Rows, witnesses[0].Rows) {
			t.Fatal("fixture: the three witnesses must be one typed identity with one content")
		}
	}
	offered := 0
	for _, table := range contract.Offer() {
		if table.View == types.RuntimeMeasurementMembers && strings.HasSuffix(table.ObservationID, "#scheduler_concurrency:1") {
			offered++
			if table.ObservationID != witnesses[0].ObservationID {
				t.Fatalf("the offered selector is not the first witness: %s", table.ObservationID)
			}
		}
	}
	if offered != 1 {
		t.Fatalf("witnesses of one identity offered %d selectors", offered)
	}
	for _, w := range witnesses {
		if id, v := contract.OfferedSelector(w.ObservationID, w.View); id != witnesses[0].ObservationID || v != w.View {
			t.Fatalf("witness %s maps to %s/%s", w.ObservationID, id, v)
		}
	}
	messages, tools := t12FinalizerRequest(t, ctx)
	for i, w := range witnesses {
		n := strings.Count(messages, t12SelectorText(w.ObservationID, w.View))
		if i == 0 && n == 0 || i > 0 && n != 0 {
			t.Errorf("witness %d listed %d times", i, n)
		}
	}
	listed := 0
	for _, line := range strings.Split(messages, "\n") {
		if strings.Contains(line, t12SelectorText(witnesses[0].ObservationID, witnesses[0].View)) && strings.Contains(line, "; content_ref=") {
			listed++
		}
	}
	if listed != 1 {
		t.Fatalf("one identity must list one selector with its content, got %d", listed)
	}
	var schema string
	for _, tool := range tools {
		if tool.Name == "emit_answer_document" {
			raw, _ := json.Marshal(tool)
			schema = string(raw)
		}
	}
	if !strings.Contains(schema, witnesses[0].ObservationID) || strings.Contains(schema, witnesses[1].ObservationID) || strings.Contains(schema, witnesses[2].ObservationID) {
		t.Fatal("the dispatched answer schema must offer exactly the first witness")
	}
	// Recovery path: a later witness's selector is checked as the offered one.
	var blocks []any
	for i, w := range witnesses {
		blocks = append(blocks, map[string]any{"id": fmt.Sprintf("members-%d", i), "kind": "table", "runtime_measurement": map[string]any{"observation_id": w.ObservationID, "view": w.View}})
	}
	raw, _ := json.Marshal(blocks)
	mapped := string(toolpkg.RuntimeMeasurementOfferedSelectors(raw, contract))
	if strings.Count(mapped, witnesses[0].ObservationID) != 3 || strings.Contains(mapped, witnesses[1].ObservationID) || strings.Contains(mapped, witnesses[2].ObservationID) {
		t.Fatalf("recovery check does not map twin selectors: %s", mapped)
	}
	// Repaired-subtree path (§391 N7): the agent's normalizer validates a
	// repaired answer argument with the same mapping.
	args, _ := json.Marshal(map[string]any{"blocks": blocks})
	if checked := answerOfferedSelectorsForRepairCheck(ctx)("emit_answer_document", args); strings.Contains(string(checked), witnesses[1].ObservationID) || !strings.Contains(string(checked), witnesses[0].ObservationID) {
		t.Fatalf("repair check does not map twin selectors: %s", checked)
	}
	if checked := answerOfferedSelectorsForRepairCheck(ctx)("emit_answer_document_patch", args); strings.Contains(string(checked), witnesses[1].ObservationID) || !strings.Contains(string(checked), witnesses[0].ObservationID) {
		t.Fatalf("patch repair check does not map twin selectors: %s", checked)
	}
	if checked := answerOfferedSelectorsForRepairCheck(ctx)("emit_investigation_complete", args); string(checked) != string(args) {
		t.Fatal("the repair check maps only answer arguments")
	}
	// Binding: every witness's own selector binds its complete original.
	all := append([]any{map[string]any{"id": "summary", "kind": "summary", "text": "同一窗口的同一张表。"}}, blocks...)
	emit, _ := json.Marshal(map[string]any{"blocks": all})
	out, err := (&toolpkg.EmitAnswerDocument{}).Execute(types.ToolBusContext(ctx, types.AgentFinalizer), emit)
	if err != nil || !out.Success {
		t.Fatalf("witness selectors: %v / %s", err, out.Summary)
	}
	bound := map[string]bool{}
	for _, block := range ctx.Mutable.AnswerDocumentV2().Blocks {
		if block.RuntimeMeasurement != nil && block.RuntimeMeasurement.IsBound() {
			for _, w := range witnesses {
				if block.RuntimeMeasurement.ObservationID == w.ObservationID && reflect.DeepEqual(block.RuntimeMeasurement.BoundTable.Rows, w.Rows) {
					bound[w.ObservationID] = true
				}
			}
		}
	}
	if len(bound) != 3 {
		t.Fatalf("a witness's own selector no longer binds its complete table: %d", len(bound))
	}
}

// §391 B1: an explorer-selected receipt the finalizer echoes or counts is
// echoed as the offered selector of its typed identity, and its presence and
// completeness are those of the offered view — whichever witness the
// explorer named (the explorer's own offer keeps every witness). The request
// lines about the selected table are the same, call for call, as when the
// explorer named the first witness — also when it named the first and a later
// witness together: witnesses of one identity list and count one selector.
//
// units_native_refs / units_support_refs (§391 B1, fix-up X1): the explorer's
// independent interpretation unit addresses the selected witness by native
// row reference or by support reference; the finalizer prints the unit with
// the offered selector, the same bytes whichever witness was selected, and
// never names a later witness. units_support_refs_restored: the same unit
// in a handoff restored from its stored record (not the live acceptance) is
// printed through the same decision.
func TestT12ExplorerSelectedWitnessIsEchoedAsTheOfferedSelector(t *testing.T) {
	for _, mode := range []string{"handoff", "answer_display", "member_set", "units_native_refs", "units_support_refs", "units_support_refs_restored"} {
		var first, firstUnits []string
		witnesses := 3
		if mode == "member_set" {
			witnesses = 2
		}
		for pick := 0; pick <= witnesses; pick++ {
			name := fmt.Sprintf("%s/witness%d", mode, pick)
			if pick == witnesses {
				name = mode + "/first_and_later"
			}
			t.Run(name, func(t *testing.T) {
				var ctx *types.AgentContext
				suffix := "#scheduler_concurrency:1"
				if mode == "member_set" {
					ctx, suffix = t12IOMemberSetContext(t), ""
				} else {
					ctx, _ = hmc302MeasurementContext(t)
				}
				contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
				var calls []string
				byCall := map[string][]types.AnswerRuntimeMeasurementReceipt{}
				for _, table := range contract.Choices() {
					if mode == "member_set" {
						if table.View != types.RuntimeMeasurementMembers || table.MemberSet == nil || table.MemberSet.PopulationID != "accepted_io_pairs" || table.MemberSet.ParentGroup["endpoint_family"] != "block_bio" || table.MemberSet.ParentGroup["operation"] != "R" {
							continue
						}
						_, member, _ := strings.Cut(table.ObservationID, "#")
						suffix = "#" + member
					} else if !strings.HasSuffix(table.ObservationID, suffix) {
						continue
					}
					call, _, _ := strings.Cut(table.ObservationID, "#")
					if _, ok := byCall[call]; !ok {
						calls = append(calls, call)
					}
					byCall[call] = append(byCall[call], types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View})
				}
				if len(calls) != witnesses {
					t.Fatalf("fixture: %d witnessing calls, got %d", witnesses, len(calls))
				}
				var selected []types.AnswerRuntimeMeasurementReceipt
				if pick == witnesses {
					selected = append(append(selected, byCall[calls[0]]...), byCall[calls[witnesses-1]]...)
				} else {
					selected = byCall[calls[pick]]
				}
				n := len(byCall[calls[0]])
				for k, r := range selected {
					if id, v := contract.OfferedSelector(r.ObservationID, r.View); id != byCall[calls[0]][k%n].ObservationID || v != r.View {
						t.Fatalf("fixture: witness %d of %s/%s is not one identity with the first call's table", pick, r.ObservationID, r.View)
					}
				}
				t12AcceptExplorerSelection(t, ctx, mode, selected)
				messages := dependencyObservationMessages(t, ctx.ShallowClone())
				for k, r := range selected {
					offered := byCall[calls[0]][k%n]
					if !strings.Contains(messages, t12SelectorText(offered.ObservationID, offered.View)) {
						t.Errorf("the offered selector of a selected view is not in the request: %s/%s", offered.ObservationID, offered.View)
					}
					if r.ObservationID != offered.ObservationID && strings.Contains(messages, r.ObservationID) {
						t.Errorf("the request names a later witness the answer schema does not offer: %s", r.ObservationID)
					}
				}
				if strings.HasPrefix(mode, "units_") {
					// Only the printed copy changes: the handoff the
					// finalizer read (live or restored) still names the
					// explorer's own selectors, in order.
					h, _ := currentInvestigationNarrativeHandoff(ctx)
					if h == nil || len(h.InterpretationUnits) != 1 {
						t.Fatal("fixture: the handoff the finalizer reads has no unit")
					}
					var stored []string
					for _, ref := range h.InterpretationUnits[0].NativeRefs {
						stored = append(stored, ref.ObservationID)
					}
					stored = append(stored, h.InterpretationUnits[0].SupportRefs...)
					var want []string
					for _, r := range selected {
						want = append(want, r.ObservationID)
					}
					if !reflect.DeepEqual(stored, want) {
						t.Errorf("printing the unit changed the explorer's stored handoff: %v, want %v", stored, want)
					}
				}
				switch mode {
				case "member_set":
					if !strings.Contains(messages, "Selected during investigation for a requested member set: "+t12SelectorText(byCall[calls[0]][0].ObservationID, types.RuntimeMeasurementMembers)) {
						t.Error("the member-set selection is not echoed as the offered selector")
					}
				case "answer_display":
					if !strings.Contains(messages, "### Accepted native answer display") {
						t.Error("fixture: the accepted answer display is not listed")
					}
				case "units_native_refs", "units_support_refs", "units_support_refs_restored":
					var unit string
					for _, line := range strings.Split(messages, "\n") {
						if strings.HasPrefix(line, "- unit[0]: ") && strings.Contains(line, "T12_INDEPENDENT_CLUE") {
							unit = line
						}
					}
					if unit == "" && mode != "units_support_refs" && pick == witnesses && strings.Contains(messages, "0 of 1 declared units shown whole") {
						// Two native references carry two source-owned limit
						// sets, and a restored handoff has the smaller
						// advisory budget: the existing narrative budget
						// omits such a unit whole (the later id is still
						// never named, checked above). The live support_refs
						// mode covers the first+later unit as printed.
						break
					}
					if unit == "" {
						t.Fatal("fixture: the independent interpretation unit is not in the request")
					}
					for k := range selected {
						offered := byCall[calls[0]][k%n]
						want := strconv.Quote(offered.ObservationID)
						if mode == "units_native_refs" {
							want = `"observation_id":` + want
						}
						if !strings.Contains(unit, want) {
							t.Errorf("the unit does not print the offered selector %s: %s", offered.ObservationID, unit)
						}
					}
					if mode == "units_native_refs" && !strings.Contains(messages, "native_reference_status=current_exact_rows") {
						t.Error("fixture: the unit's native references are not current exact rows")
					}
				}
				// The selector lines of the selected table (listing, echo and
				// presence/completeness counts), with each call named by its
				// order, are the same whichever witness was selected.
				var lines, units []string
				for _, line := range strings.Split(messages, "\n") {
					for i, call := range calls {
						line = strings.ReplaceAll(line, call, fmt.Sprintf("CALL%d", i))
					}
					if strings.HasPrefix(line, "- unit[") || strings.Contains(line, "native_reference_") {
						units = append(units, line)
					}
					if strings.Contains(line, "observation_id=\"CALL") && strings.Contains(line, suffix+"\"") || strings.Contains(line, "final_retained_rows=") || strings.Contains(line, "selected views") || strings.Contains(line, "Selected during investigation") {
						lines = append(lines, line)
					}
				}
				if len(lines) == 0 {
					t.Fatal("fixture: no request line names the selected table")
				}
				if pick == 0 {
					first, firstUnits = lines, units
					return
				}
				// A unit that addresses one witness prints the same bytes
				// whichever it was; the first+later unit addresses both
				// (checked above: each as the offered selector).
				if pick < witnesses && !reflect.DeepEqual(units, firstUnits) {
					t.Errorf("a unit addressing a later witness prints other bytes than one addressing the first:\n first=%q\n later=%q", firstUnits, units)
				}
				if len(lines) != len(first) {
					t.Fatalf("a later witness is echoed or counted differently from the first: %d lines vs %d", len(lines), len(first))
				}
				for i := range lines {
					if lines[i] != first[i] {
						t.Errorf("a later witness is echoed or counted differently from the first:\n first=%s\n later=%s", first[i], lines[i])
					}
				}
			})
		}
	}
}

// §391 fix-up N-2: the explorer's own offer keeps every witness. Its
// native-fact handoff choices, its outgoing completion schema enum and a
// repair's current roster are the binding universe (Choices), not the
// finalizer's offer: a later witness of one typed identity, left out of the
// finalizer's offer, stays selectable during investigation.
func TestT12ExplorerOfferKeepsEveryWitness(t *testing.T) {
	base, _ := hmc302MeasurementContext(t)
	ctx := base.ShallowClone()
	ctx.AgentName, ctx.Stage = types.AgentExplorer, types.StageExplore
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	contract := types.BuildAnswerSemanticViewForBusContext(bus).RuntimeMeasurementContract
	offered := map[types.AnswerRuntimeMeasurementReceipt]bool{}
	for _, table := range contract.Offer() {
		offered[types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View}] = true
	}
	choices := toolpkg.NativeFactHandoffChoices(bus)
	inChoices := map[types.AnswerRuntimeMeasurementReceipt]bool{}
	for _, c := range choices {
		inChoices[c] = true
	}
	calls := map[string]bool{}
	withheld := 0
	for _, table := range contract.Choices() {
		if !strings.HasSuffix(table.ObservationID, "#scheduler_concurrency:1") {
			continue
		}
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View}
		calls[t12PublicationScope(table.ObservationID)] = true
		if !offered[r] {
			withheld++
		}
		if !inChoices[r] {
			t.Errorf("the explorer's offer leaves out a witness: %s/%s", r.ObservationID, r.View)
		}
	}
	if len(calls) != 3 || withheld == 0 {
		t.Fatalf("fixture: %d witnessing calls, %d witness view(s) outside the finalizer's offer", len(calls), withheld)
	}
	projected := projectExplorerNativeFactHandoffSchema(ctx, []llm.ToolSchema{{Name: "emit_investigation_complete", Parameters: (&toolpkg.EmitInvestigationComplete{}).Parameters()}})
	var schema struct {
		Properties map[string]struct {
			Properties map[string]struct {
				Items struct {
					Enum []types.AnswerRuntimeMeasurementReceipt `json:"enum"`
				} `json:"items"`
			} `json:"properties"`
		} `json:"properties"`
	}
	if len(projected) != 1 || json.Unmarshal(projected[0].Parameters, &schema) != nil {
		t.Fatal("fixture: no projected completion schema")
	}
	if got := schema.Properties["native_fact_handoff"].Properties["runtime_measurements"].Items.Enum; !reflect.DeepEqual(got, choices) {
		t.Fatalf("the completion schema offers other pairs than the explorer's choices: %d vs %d", len(got), len(choices))
	}
	bad := []types.AnswerRuntimeMeasurementReceipt{{ObservationID: choices[0].ObservationID, View: "unpublished"}}
	raw, _ := json.Marshal(map[string]any{"reason": "T12_SELECTION", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": map[string]any{"runtime_measurements": bad, "interpretation_role": "independent_analysis", "interpretation_units": []types.InvestigationInterpretationUnit{{Text: "T12_INDEPENDENT_CLUE", Boundaries: []string{"Not verified as a causal relation."}}}}})
	r, err := (&toolpkg.EmitInvestigationComplete{}).Execute(bus, raw)
	if err != nil || r.Success || r.Repair == nil {
		t.Fatalf("fixture: an unpublished view is not repaired: %v %+v", err, r)
	}
	var roster []types.AnswerRuntimeMeasurementReceipt
	if json.Unmarshal([]byte(r.Repair.Metadata["current_runtime_measurements"]), &roster) != nil || !reflect.DeepEqual(roster, choices) {
		t.Fatalf("the repair's current roster is not the explorer's choices: %d vs %d", len(roster), len(choices))
	}
}

// t12IOMemberSetContext is a finalizer state whose request asks for the
// accepted block_bio read pairs of one device in [1,1.01) answered from the
// capture alone, after three window_stats calls of that window (explicit,
// inherited from the request, and with only its start given):
// one typed identity per IO table, witnessed three times.
func t12IOMemberSetContext(t *testing.T) *types.AgentContext {
	t.Helper()
	file, err := filepath.EvalSymlinks(hmc275IOPath(t))
	if err != nil {
		t.Fatal(err)
	}
	start, end := 1.0, 1.01
	roster := &types.RuntimeRosterRequest{Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: map[string]string{"layer": "block", "endpoint_family": "block_bio", "device": "8,0", "operation": "R"}}
	rm := types.RequestModel{Language: "zh", Intent: types.IntentExplain, Scenario: types.ScenarioGeneric, PerfTrace: &types.PerfBundle{}, Predicates: types.SemanticPredicates{HasPerMemberTable: true},
		RequestedAnswerDimensions:   &types.RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1, Dimensions: []types.RequestedAnswerDimension{{Index: 1, Role: types.RequestedAnswerDimensionMemberSet, Required: true, Label: "读请求", RuntimeRoster: roster}}},
		RuntimeQuestionProfile:      &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration}},
		ExternalObservationPolicy:   &types.ExternalObservationPolicy{CurrentSourceMode: types.ExternalObservationCurrentSourceExclude, ExclusionKind: types.ExternalObservationSourceExclusionExplicitUserBoundary, SourceQuotes: []string{"只看 trace"}},
		RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "[1,1.01) 秒"}}
	dir := t.TempDir()
	ctx := &types.AgentContext{RepoRoot: filepath.Dir(file), WorkDir: dir, Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize,
		Mutable: types.NewMutableState("列出这个窗口内 8,0 设备 block_bio 读请求"), AnalysisIR: &types.AnalysisIR{RequestModel: rm, AnswerContract: types.AnswerContract{Language: "zh"}},
		RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: file, Carrier: "path"}}}}
	ctx.Mutable.SetRequestModel(rm)
	var results []types.ToolResult
	for _, args := range []map[string]any{{"time_start": start, "time_end": end}, {}} {
		args["source"], args["path"], args["view"] = "path", file, "window_stats"
		raw, _ := json.Marshal(args)
		out, err := (&toolpkg.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
		if err != nil || !out.Success {
			t.Fatalf("public query %v: %v / %s", args, err, out.Summary)
		}
		results = append(results, types.AttachToolHandoffCarrier(out))
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(results, nil, nil)})
	return ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
}

func t12AcceptExplorerSelection(t *testing.T, ctx *types.AgentContext, mode string, selected []types.AnswerRuntimeMeasurementReceipt) {
	t.Helper()
	params := map[string]any{"reason": "T12_SELECTION", "confidence": "high", "result_kind": "resolved"}
	unit := types.InvestigationInterpretationUnit{Text: "T12_INDEPENDENT_CLUE", Boundaries: []string{"Not verified as a causal relation."}}
	for _, r := range selected {
		switch mode {
		case "units_native_refs":
			unit.NativeRefs = append(unit.NativeRefs, types.InvestigationNativeRowReference{ObservationID: r.ObservationID, View: r.View, RowIndices: []int{0}})
		case "units_support_refs", "units_support_refs_restored":
			unit.SupportRefs = append(unit.SupportRefs, r.ObservationID)
		}
	}
	handoff := map[string]any{
		"runtime_measurements": selected, "interpretation_role": "independent_analysis",
		"interpretation_units": []types.InvestigationInterpretationUnit{unit},
	}
	switch mode {
	case "handoff", "units_native_refs", "units_support_refs", "units_support_refs_restored":
		params["native_fact_handoff"] = handoff
	case "answer_display":
		handoff["answer_display"] = selected
		params["native_fact_handoff"] = handoff
	case "member_set":
		params["runtime_measurement_member_sets"] = selected
	}
	raw, _ := json.Marshal(params)
	r, err := (&toolpkg.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !r.Success {
		t.Fatalf("explorer %s selection was not accepted: %v %s", mode, err, r.Summary)
	}
	switch mode {
	case "member_set":
		if len(ctx.Mutable.InvestigationMeasurementMemberSets()) == 0 {
			t.Fatal("member set not retained")
		}
	default:
		if ctx.Mutable.AcceptedInvestigationNativeFactHandoff() == nil {
			t.Fatal("native fact handoff not accepted")
		}
	}
	if mode == "units_support_refs_restored" {
		// The stored record of the accepted handoff, without the live
		// acceptance: the finalizer reads it on its restored path.
		wire, _ := json.Marshal(ctx.Mutable.AcceptedInvestigationNativeFactHandoff())
		var restored types.InvestigationNativeFactHandoff
		if err := json.Unmarshal(wire, &restored); err != nil {
			t.Fatal(err)
		}
		reason := ctx.Mutable.StableInvestigationCompleteReason()
		ta := *ctx.Mutable.TurnAArtifacts()
		ta.AcceptedClosureReason, ta.AcceptedNativeFactHandoff = reason, &restored
		ctx.Mutable.ResetInvestigationComplete()
		ctx.Mutable.SetTurnAArtifacts(ta)
		ctx.Mutable.SetInvestigationComplete(reason)
		if ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
			t.Fatal("fixture: the restored handoff is the live acceptance")
		}
		if h, accepted := currentInvestigationNarrativeHandoff(ctx); h == nil || accepted {
			t.Fatal("fixture: the finalizer does not read the restored handoff")
		}
	}
}

// t12DenseIOPath is a capture with eighty dense block requests on eight
// devices in [1,1.01): its IO tables need more than the 128 preview rows.
func t12DenseIOPath(t *testing.T) string {
	t.Helper()
	var trace strings.Builder
	trace.WriteString("# tracer: nop\n")
	for round := 0; round < 10; round++ {
		for device := 0; device < 8; device++ {
			start := 1 + float64(round)*.0008 + float64(device)*.00002
			sector := 1000 + round*100 + device*8
			fmt.Fprintf(&trace, "reader-40 (40) [001] .... %.6f: block_rq_issue: 8,%d R 4096 () %d + 8 [reader]\n", start, device, sector)
			fmt.Fprintf(&trace, "irq-80 (2) [001] .... %.6f: block_rq_complete: 8,%d R () %d + 8 [0]\n", start+.00001, device, sector)
		}
	}
	path := filepath.Join(t.TempDir(), "many-requests.systrace")
	if err := os.WriteFile(path, []byte(trace.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// §391 T2 tiered preview rows, at the finalizer entry: a repeated
// publication leaves the 32-group roster bound, so a distinct table beyond it
// is listed; the tables the witness-positional bound admitted keep exactly the
// preview rows they get without the newcomer, and newcomers take only the
// rows those leave unused.
func TestT12TieredPreviewRowsAtTheFinalizerEntry(t *testing.T) {
	// One process per call: the first process queried twice (explicit window,
	// then the request's window inherited: one identity, so the second call's
	// table is a twin that takes a place of the witness-positional bound),
	// then one further process per call past the 32-table bound. Each
	// process's timeline is its own content; the last positionally admitted
	// process and the newcomer after it cycle often enough that the 128 preview
	// rows bind once the newcomer competes for them.
	const processes = 34
	queries := []map[string]any{{"pid": 101}, {"pid": 101, "time_start": nil, "time_end": nil}}
	for pid := 102; pid < 101+processes; pid++ {
		queries = append(queries, map[string]any{"pid": pid})
	}
	ctx, _ := hmc302MeasurementContextFromParams(t, t12ProcessesTrace(processes, func(i int) int {
		switch i {
		case 30: // the last positionally admitted process
			return 12
		case 31: // the newcomer: fewer rows left to complete than pid 131
			return 7
		}
		return 1
	}), queries)
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	positional, _ := runtimeMeasurementHandoffRoster(contract.Choices(), 32)
	offered, _ := runtimeMeasurementHandoffRoster(contract.Offer(), 32)
	admitted := map[string]bool{}
	for _, table := range positional {
		admitted[table.ObservationID] = true
	}
	budgetKeys := func(keys []string, witnesses []runtimeMeasurementContentWitness) []string {
		for i, witness := range witnesses {
			if witness.key != "" {
				keys[i] = witness.budgetKey()
			}
		}
		return keys
	}
	// Today's allocation: the witness-positional roster with today's keys.
	positionalKeys := runtimeMeasurementPreviewIdentities(ctx, positional, &answerDocNativePresentationReceipt{})
	positionalKeys = budgetKeys(positionalKeys, runtimeMeasurementContentWitnesses(ctx, positional, positionalKeys))
	today := runtimeMeasurementDistinctPreviewRows(positional, positionalKeys)
	todayBySelector, todayByKey := map[string]int{}, map[string]int{}
	used := 0
	for i, table := range positional {
		todayBySelector[table.ObservationID+"/"+string(table.View)] = today[i]
		if _, held := todayByKey[positionalKeys[i]]; !held {
			todayByKey[positionalKeys[i]] = today[i]
		}
		used += today[i]
	}
	// The renderer's allocation over the offer.
	keys, witnesses, _ := runtimeMeasurementRosterKeys(ctx, &answerDocNativePresentationReceipt{}, offered, positional, admitted)
	keys = budgetKeys(keys, witnesses)
	lane := runtimeMeasurementDistinctPreviewRowsTiered(offered, keys, admitted)
	laneByKey := map[string]int{}
	newcomers, newcomerRows := 0, 0
	for i, table := range offered {
		if _, held := laneByKey[keys[i]]; !held {
			laneByKey[keys[i]] = lane[i]
		}
		selector := table.ObservationID + "/" + string(table.View)
		if admitted[table.ObservationID] {
			if lane[i] != todayBySelector[selector] {
				t.Errorf("a positionally admitted table's allocation changed: %s %d rows, %d without the newcomers", selector, lane[i], todayBySelector[selector])
			}
			continue
		}
		newcomers++
		newcomerRows += lane[i]
	}
	if newcomers == 0 || used >= 128 || newcomerRows == 0 || used+newcomerRows > 128 {
		t.Fatalf("fixture/allocation: %d newcomers take %d rows; admitted tables keep %d of 128", newcomers, newcomerRows, used)
	}
	// The fixture binds: one allocation over the whole offer would move rows
	// of an admitted table to the newcomer.
	binds := false
	for i, n := range runtimeMeasurementDistinctPreviewRows(offered, keys) {
		binds = binds || admitted[offered[i].ObservationID] && n != lane[i]
	}
	if !binds {
		t.Fatal("fixture: the preview budget does not bind once the newcomer competes")
	}
	// At the entry: every listed table previews exactly the rows its body was
	// allocated, and a positionally admitted table exactly today's rows.
	messages := dependencyObservationMessages(t, ctx)
	line := regexp.MustCompile(`observation_id="([^"]+)" view="([a-z]+)"[^\n]*?; output_rows=(\d+); preview_omitted_rows=(\d+)`)
	shown := map[string]int{}
	for _, m := range line.FindAllStringSubmatch(messages, -1) {
		var retained, omitted int
		fmt.Sscan(m[3], &retained)
		fmt.Sscan(m[4], &omitted)
		shown[m[1]+"/"+m[2]] = retained - omitted
	}
	checked, newcomersShown := 0, 0
	for i, table := range offered {
		selector := table.ObservationID + "/" + string(table.View)
		rows, listed := shown[selector]
		if !listed {
			t.Errorf("offered table %s is not listed at the entry", selector)
			continue
		}
		if rows != laneByKey[keys[i]] {
			t.Errorf("listed %s previews %d rows; its body was allocated %d", selector, rows, laneByKey[keys[i]])
		}
		if admitted[table.ObservationID] {
			checked++
			j := -1
			for k, prior := range positional {
				if prior.ObservationID == table.ObservationID && prior.View == table.View {
					j = k
				}
			}
			if j < 0 || rows != todayByKey[positionalKeys[j]] {
				t.Errorf("a positionally admitted table previews %d rows at the entry, today's form %d: %s", rows, todayByKey[positionalKeys[max(j, 0)]], selector)
			}
			continue
		}
		if rows > 0 {
			newcomersShown++
		}
	}
	if checked == 0 || newcomersShown == 0 {
		t.Fatalf("entry: %d admitted tables checked, %d newcomers previewed", checked, newcomersShown)
	}
	// A twin selector (a later witness of an offered identity) is never listed.
	twins := 0
	for _, table := range contract.Choices() {
		id, view := contract.OfferedSelector(table.ObservationID, table.View)
		if id == table.ObservationID && view == table.View {
			continue
		}
		twins++
		if _, listed := shown[table.ObservationID+"/"+string(table.View)]; listed {
			t.Errorf("twin selector %s/%s is listed beside its offered selector %s/%s", table.ObservationID, table.View, id, view)
		}
	}
	if twins == 0 {
		t.Fatal("fixture: no twin selector")
	}
}

// t12ProcessesTrace is a scheduler capture of n single-thread processes
// (pids 101..), each sleeping, woken and switched back in cycles(i) times
// inside [2, 2.02).
func t12ProcessesTrace(n int, cycles func(i int) int) string {
	var b strings.Builder
	b.WriteString("# tracer: nop\n#           TASK-PID   CPU#    TIMESTAMP  FUNCTION\n")
	for i := 0; i < n; i++ {
		pid, cpu := 101+i, i%4+1
		for c := 0; c < cycles(i); c++ {
			ts := 2.0 + float64(c)*0.0015 + float64(i)*0.00001
			fmt.Fprintf(&b, "     w%d-%d   (  %d) [%03d] .... %.6f: sched_switch: prev_comm=w%d prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=idle/%d next_pid=0 next_prio=120\n", pid, pid, pid, cpu, ts, pid, pid, cpu)
			fmt.Fprintf(&b, "     irq-2   (    2) [%03d] .... %.6f: sched_wakeup: comm=w%d pid=%d prio=120 target_cpu=%03d\n", cpu, ts+0.0005, pid, pid, cpu)
			fmt.Fprintf(&b, "     w%d-%d   (  %d) [%03d] .... %.6f: sched_switch: prev_comm=idle/%d prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=w%d next_pid=%d next_prio=120\n", pid, pid, pid, cpu, ts+0.001, cpu, pid, pid)
		}
	}
	return b.String()
}

// t12TruncatedRankQueries are a window_stats call and a capacity-truncated
// root_cause_rank call (one candidate seat) of one window and row limit: the
// rank call re-publishes the window_stats call's lane-free window-scoped
// tables (its own sweep is anchored on its chain), and every record it
// publishes carries its call's capacity stamp.
var t12TruncatedRankQueries = []map[string]any{{"view": "window_stats", "time_end": 2.02, "limit": 1}, {"view": "root_cause_rank", "time_end": 2.02, "limit": 1}}

// t12TruncatedThreeQueries add, between the two, an untruncated wakeup_chain
// call on the window_stats call's (plain) lane: it re-publishes that call's
// target account, so the handoff carries a witnessed table.
var t12TruncatedThreeQueries = []map[string]any{t12TruncatedRankQueries[0], {"view": "wakeup_chain", "time_end": 2.02, "limit": 1}, t12TruncatedRankQueries[1]}

func t12PublicationScope(id string) string {
	scope, _, _ := strings.Cut(strings.TrimPrefix(id, "trace_query:"), "#")
	return scope
}

// §391 B2 / T2 at the finalizer entry. The capacity-truncated call's stamp is
// typed producer provenance, a locator in both guards: its window-scoped
// tables are twins of the untruncated call's, listed once — in the record
// listings, the roster and the typed handoff, where a ref of the twin's table
// is named by the first witness and takes one slot across all carriers —
// while the call-level truncation fact stays visible on that call's own
// records.
func TestT12TruncatedCallTablesAreListedOnceWithTheCallTruncationVisible(t *testing.T) {
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedThreeQueries)
	for i, result := range results {
		for _, r := range result.Observations {
			if r.TraceQueryCallCapacityStamped() != (i == 2) {
				t.Fatalf("fixture: call %d record %s stamped=%t", i, r.ID, r.TraceQueryCallCapacityStamped())
			}
		}
	}
	first, truncated := t12PublicationScope(results[0].Observations[0].ID), t12PublicationScope(results[2].Observations[0].ID)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	truncatedTwins := 0
	for twin, rep := range twins {
		if t12PublicationScope(rep) != first || t12PublicationScope(twin) == first {
			t.Fatalf("twin %s -> %s is not a later copy of the first witness's table", twin, rep)
		}
		if t12PublicationScope(twin) == truncated {
			truncatedTwins++
		}
	}
	if truncatedTwins == 0 {
		t.Fatal("the truncated call's window-scoped tables are not twins of the untruncated call's: the call stamp was read as content")
	}
	messages := dependencyObservationMessages(t, ctx)
	for twin := range twins {
		if strings.Contains(messages, twin) {
			t.Errorf("twin %s is named by the request", twin)
		}
	}
	refs := regexp.MustCompile("observation=`([^`]+)`").FindAllStringSubmatch(messages, -1)
	listed, repListed := map[string]int{}, 0
	reps := map[string]bool{}
	for _, rep := range twins {
		reps[rep] = true
	}
	for _, m := range refs {
		listed[m[1]]++
		if reps[m[1]] {
			repListed++
		}
	}
	for id, n := range listed {
		if reps[id] && n > 1 {
			t.Errorf("the handoff lists the table of %s %d times", id, n)
		}
	}
	if repListed == 0 {
		t.Fatal("fixture: no witnessed table is listed in the typed handoff")
	}
	stamped := false
	for _, line := range strings.Split(messages, "\n") {
		stamped = stamped || strings.Contains(line, truncated) && strings.Contains(line, types.TraceNoteKeyCapacityTruncated+"=true")
	}
	if !stamped {
		t.Fatal("the truncated call's truncation fact is not visible on any of its own records")
	}
}

// §391 fix-up X2: the call-level truncation fact is the call's own and is
// stated once per call on that call's query_record line. It stays visible
// when the only record of the truncated call kept beside its twins is a
// principal record whose shown notes (bounded per row) leave the stamp out —
// the shape of a finalizer request whose truncated call is answered by its
// ranked principal row alone. The untruncated calls' lines say nothing of
// truncation, and the request's own check (B2 instrument) finds no stamped
// call that is named without its fact.
func TestT12TruncatedCallFactStaysVisibleWithAPrincipalOnlyKeptRecord(t *testing.T) {
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedThreeQueries)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	var kept []types.ObservationRecord
	principals := 0
	for _, r := range results[2].Observations {
		_, twin := twins[r.ID]
		switch {
		case twin:
			kept = append(kept, r)
		case strings.HasSuffix(r.ID, "#root_cause_rank:1") && r.TraceQueryCallCapacityStamped():
			kept = append(kept, r)
			principals++
		}
	}
	if principals == 0 || len(kept) == principals {
		t.Fatalf("fixture: the truncated call keeps %d principal record(s) and %d twin(s)", principals, len(kept)-principals)
	}
	results = append([]types.ToolResult(nil), results...)
	results[2].Observations = kept
	// A causal question: the ranked principal rows are listed.
	rm := ctx.AnalysisIR.RequestModel
	rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis}
	ctx.AnalysisIR.RequestModel = rm
	ctx.Mutable.SetRequestModel(rm)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(results, nil, nil)})
	ctx = ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
	truncated := "trace_query:" + t12PublicationScope(kept[0].ID)
	if len(types.TraceWindowTableRecordTwinsForAgentContext(ctx)) == 0 {
		t.Fatal("fixture: the kept window-scoped records are no longer twins")
	}
	messages, _ := t12FinalizerRequest(t, ctx)
	stated, rowStamps := 0, 0
	for _, line := range strings.Split(messages, "\n") {
		if !strings.HasPrefix(line, "- query_record=`") {
			if strings.Contains(line, truncated) && strings.Contains(line, types.TraceQueryCallCapacityStampNote) {
				rowStamps++
			}
			continue
		}
		onTruncated := strings.HasPrefix(line, "- query_record=`"+truncated+"`")
		if onTruncated {
			stated++
		}
		if strings.Contains(line, types.TraceQueryCallCapacityStampNote) != onTruncated {
			t.Errorf("the call-level truncation fact is on the wrong query line (truncated call %t): %s", onTruncated, line)
		}
	}
	if stated != 1 {
		t.Fatalf("the truncated call's query line is stated %d times", stated)
	}
	check := answerRequestCallCapacityStamps(t12LedgerInput(ctx), []llm.Message{{Role: "user", Content: messages}})
	if !reflect.DeepEqual(check.Stamped, []string{truncated}) || !reflect.DeepEqual(check.LineStated, []string{truncated}) || len(check.NamedNotVisible) != 0 {
		t.Fatalf("the request's own check of the call's truncation fact: %+v", check)
	}
	// The check sees the class it guards: the same request without the query
	// line's fact names the truncated call without it (the shape before the
	// fix-up).
	if hidden := answerRequestCallCapacityStamps(t12LedgerInput(ctx), []llm.Message{{Role: "user", Content: strings.ReplaceAll(messages, "; "+types.TraceQueryCallCapacityStampNote, "")}}); !reflect.DeepEqual(hidden.Named, []string{truncated}) ||
		len(hidden.LineStated) != 0 || !reflect.DeepEqual(hidden.NamedNotVisible, []string{truncated}) {
		t.Fatalf("the check does not see a truncated call named without its fact: %+v", hidden)
	}
	// The shape: the call's kept principal row is listed, and its bounded
	// notes leave the stamp out — no row line of the call shows it.
	if !strings.Contains(messages, kept[0].ID+"`") || rowStamps != 0 {
		t.Fatalf("fixture: the principal row of the truncated call is listed %t; row lines showing the stamp themselves: %d", strings.Contains(messages, kept[0].ID+"`"), rowStamps)
	}
}

// §391 T2 at the finalizer entry: the typed handoff accounts a ref to a
// repeated publication of a table by the table's first witness. When the
// first witness is presented in the fact/coverage sections the ref is counted
// as a repeat of content published there under another observation id (§391
// R-391-4: "already published" counts refs presented under their own id
// only); when it is not presented but already listed above, the ref is
// counted on its own line as a republication; it never takes a preview slot
// of its own.
func TestT12TypedHandoffCountsARepeatedPublicationAsItsFirstWitness(t *testing.T) {
	path := hmc275IOPath(t)
	ctx, _ := hmc275IOContext(t, []string{path, path}, []map[string]any{{"time_start": 1.0, "time_end": 1.01}, {}})
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	presented := answerDocPresentedNativeObservationIDs(ctx)
	messages := dependencyObservationMessages(t, ctx)
	i := strings.Index(messages, "## Typed Repair And Evidence Handoff")
	if i < 0 {
		t.Fatal("fixture: no typed handoff in the request")
	}
	section := messages[i:]
	if j := strings.Index(section[1:], "\n## "); j >= 0 {
		section = section[:j+1]
	}
	carriers := answerDocToolHandoffCarriersForFinalizer(ctx, ctx.Mutable.TurnAArtifacts().HandoffCarriers)
	if len(carriers) != 1 {
		t.Fatalf("fixture: one handoff carrier, got %d", len(carriers))
	}
	f := i2ReadHandoff(t, ctx)
	already, elsewhere, presentedTwins, republished, repeats := 0, 0, 0, 0, 0
	for _, ref := range carriers[0].ObservationRefs {
		id := strings.TrimSpace(ref.ID)
		rep, twin := twins[id]
		listedAs := id
		if twin {
			repeats++
			listedAs = rep
		}
		_, detailed := f.details[listedAs]
		switch {
		case presented[id] && !detailed:
			already++
		case twin && presented[rep] && !detailed:
			elsewhere++
			presentedTwins++
		case f.elsewhere[id] != "" && !detailed:
			elsewhere++
		case twin:
			if !strings.Contains(section, "observation=`"+rep+"`") {
				t.Fatalf("fixture: the first witness %s of an unpresented repeat is not listed above", rep)
			}
			republished++
		}
	}
	if repeats == 0 || republished == 0 || already == 0 || presentedTwins == 0 {
		t.Fatalf("fixture: repeats %d, of them republished %d, of a presented first witness %d; already published %d", repeats, republished, presentedTwins, already)
	}
	if want := fmt.Sprintf("  - %d observation(s) already published in the fact/coverage sections;", already); !strings.Contains(section, want) {
		t.Errorf("the refs presented under their own id are not counted as already published (want %q):\n%s", want, section)
	}
	if want := fmt.Sprintf("  - %d observation(s) repeat the content of another observation published in the fact/coverage sections;", elsewhere); !strings.Contains(section, want) {
		t.Errorf("a repeated publication of a presented table is not counted as a repeat of content published under another id (want %q):\n%s", want, section)
	}
	if want := t12HandoffRepeatLine(republished); !strings.Contains(section, want) {
		t.Errorf("a repeated publication of a listed table is not counted as a republication (want %q):\n%s", want, section)
	}
	for twin := range twins {
		if strings.Contains(section, twin) {
			t.Errorf("a repeated publication takes a preview slot of its own: %s", twin)
		}
	}
}

// §391 N9, fix-up N-4 (c07): the lead is written from exactly one
// republication on, and only then.
func TestT12RepublicationLeadIsWrittenFromOneRepublicationOn(t *testing.T) {
	for _, n := range []int{-1, 0} {
		if got := answerDocRepeatedWindowTablesNote(n); got != "" {
			t.Fatalf("%d republications: %q", n, got)
		}
	}
	for _, n := range []int{1, 2} {
		if got := answerDocRepeatedWindowTablesNote(n); got != fmt.Sprintf("- %d deterministic query observation(s) repeat a window measurement that another query published first; this answer-writing view and its counts leave them out. They remain in the full ledger.\n\n", n) {
			t.Fatalf("%d republication(s): the lead is not written: %q", n, got)
		}
	}
}

// §391 N9: every count of the finalizer's observation view (runtime and
// trace observations, presentation candidates, omitted navigation, records
// outside the window) counts a repeated window-table publication once. On
// each form the view takes — records listed, none left in the view, every
// listed record republished by the log reader authority — its lead says how
// many republications it left out, once, in the request and in the direct
// render; a view without any keeps today's bytes.
func TestT12ObservationViewSaysItsCountsLeaveRepeatedPublicationsOut(t *testing.T) {
	path := hmc275IOPath(t)
	const lead = " deterministic query observation(s) repeat a window measurement that another query published first; this answer-writing view and its counts leave them out. They remain in the full ledger.\n\n"
	elsewhere := func(ctx *types.AgentContext) {
		start, end := 5.0, 6.0
		window := types.RuntimeArtifactTimeWindow{TimeStart: &start, TimeEnd: &end, SourceQuote: "5-6"}
		profile := ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile
		profile.TimeStart, profile.TimeEnd = &start, &end
		profile.Comparison = &types.RuntimeArtifactComparisonScope{
			Baseline: types.RuntimeArtifactComparisonSide{Path: path, RuntimeArtifactTimeWindow: window},
			Current:  types.RuntimeArtifactComparisonSide{Path: path + ".other", RuntimeArtifactTimeWindow: window}}
	}
	for _, tc := range []struct {
		name    string
		params  []map[string]any
		prepare func(*types.AgentContext)
		header  bool
	}{
		{"listed", []map[string]any{{"time_start": 1.0, "time_end": 1.01}, {}}, nil, true},
		{"none_left_in_view", []map[string]any{{"time_start": 1.0, "time_end": 1.01}, {}}, elsewhere, false},
		{"log_reader_authority", []map[string]any{{"time_start": 1.0, "time_end": 1.01}, {}}, func(ctx *types.AgentContext) {
			elsewhere(ctx)
			ctx.Mutable.SetLogTriage(&types.LogBundle{Errors: []types.LogError{{}, {}}})
		}, false},
		{"one_query", []map[string]any{{"time_start": 1.0, "time_end": 1.01}}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := make([]string, len(tc.params))
			for i := range paths {
				paths[i] = path
			}
			ctx, _ := hmc275IOContext(t, paths, tc.params)
			if tc.prepare != nil {
				tc.prepare(ctx)
			}
			ledger := answerDocObservationLedger(ctx)
			twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
			repeats := 0
			for _, record := range ledger.Records {
				if _, twin := twins[record.ID]; twin {
					repeats++
				}
			}
			if (repeats > 0) != (tc.name != "one_query") {
				t.Fatalf("fixture: %d repeated publications", repeats)
			}
			want := fmt.Sprintf("- %d%s", repeats, lead)
			for _, view := range []struct{ name, text string }{
				{"direct render", renderAnswerDocObservationLedger(ctx)},
				{"finalizer request", dependencyObservationMessages(t, ctx)},
			} {
				if got := strings.Count(view.text, lead); repeats == 0 && got != 0 || repeats > 0 && (got != 1 || !strings.Contains(view.text, want)) {
					t.Errorf("%s: the view's lead does not say once that %d republication(s) are left out of its counts (%d lead(s))", view.name, repeats, got)
				}
				if strings.Contains(view.text, "## Observation Ledger") != tc.header {
					t.Fatalf("fixture: %s: the view's form changed (ledger header %v)", view.name, !tc.header)
				}
			}
			if tc.name != "listed" {
				return
			}
			// The counts it words: the listed form's runtime observations are
			// the ledger's records less the republications.
			messages := dependencyObservationMessages(t, ctx)
			if want := fmt.Sprintf("- runtime_observations=%d; deterministic_runtime_queries=%d;", len(ledger.Records)-repeats, len(ledger.Records)-repeats); !strings.Contains(messages, want) {
				t.Errorf("the runtime observation count is not the view's count (want %q)", want)
			}
		})
	}
}

// §391 B2 instrument at the observer: the first finalizer request an observer
// sees carries the check of that very request — the measurement-table ids it
// names, none of them shown without being offered or mapped to an offered
// selector — and a repeated publication's own id is never among those named.
func TestT12ObservedFinalizerRequestCarriesTheMeasurementTableCheck(t *testing.T) {
	ctx, _ := hmc302MeasurementContext(t)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	if len(twins) == 0 {
		t.Fatal("fixture: no repeated publication")
	}
	seen, _, err := observedFinalizerRequestOn(t, ctx, nil, 0, nil)
	if err == nil || len(seen) != 1 {
		t.Fatalf("expected one observed first request: %d (%v)", len(seen), err)
	}
	check := seen[0].MeasurementTables
	if len(check.TableIDs) == 0 || len(check.Named) == 0 || len(check.ShownNotOffered) != 0 {
		t.Fatalf("the observed request carries no clean measurement-table check: tables %d, named %d, shown but not offered %v", len(check.TableIDs), len(check.Named), check.ShownNotOffered)
	}
	if again := answerRequestMeasurementTables(t12LedgerInput(ctx), seen[0].Messages, seen[0].Tools); !reflect.DeepEqual(again, check) {
		t.Fatalf("the observed check is not the check of the observed request:\n observed=%+v\n of request=%+v", check, again)
	}
	for _, id := range check.Named {
		if _, twin := twins[id]; twin {
			t.Errorf("the request names a repeated publication: %s", id)
		}
	}
	// Fix-up N-7: the check counts the twin record ids the request names
	// (whole tokens, any surface) — none here, one when a line names one.
	if len(check.NamedTwins) != 0 {
		t.Errorf("the observed request names twin record ids: %v", check.NamedTwins)
	}
	for twin := range twins {
		named := answerRequestMeasurementTables(t12LedgerInput(ctx), append(append([]llm.Message(nil), seen[0].Messages...), llm.Message{Role: "user", Content: "see " + twin + "."}), seen[0].Tools)
		if !reflect.DeepEqual(named.NamedTwins, []string{twin}) {
			t.Errorf("a named twin record id is not counted: %v", named.NamedTwins)
		}
		break
	}
	// Fix-up X2: the observer carries the request's own call-capacity check.
	if again := answerRequestCallCapacityStamps(t12LedgerInput(ctx), seen[0].Messages); !reflect.DeepEqual(again, seen[0].CallCapacityStamps) || len(again.NamedNotVisible) != 0 {
		t.Fatalf("the observed call-capacity check is not the request's own, or a stamped call is named without its fact:\n observed=%+v\n of request=%+v", seen[0].CallCapacityStamps, again)
	}
}

// §391 N6: a memo-served result (the verbatim copy an identical repeated call
// returns) takes the same decision as a fresh one. Here both calls stand in
// the finalizer input only as their memo-served copies: the copies' window-
// scoped records and their tables are twins together, so the rank copy's
// tables leave the offer exactly as its records leave the listings, and every
// table id the request names is offered or maps to an offered selector.
func TestT12MemoServedResultTakesTheSameDecision(t *testing.T) {
	queries := append(append([]map[string]any(nil), t12TruncatedRankQueries...), t12TruncatedRankQueries...)
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), queries)
	if results[0].ReusedFromRunMemo || results[1].ReusedFromRunMemo || !results[2].ReusedFromRunMemo || !results[3].ReusedFromRunMemo {
		t.Fatal("fixture: the repeated calls must be served from the run memo")
	}
	kept := []types.ToolResult{results[2], results[3]}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: kept, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(kept, nil, nil)})
	ctx = ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	twins := contract.TraceWindowTableRecordTwins()
	if len(twins) == 0 {
		t.Fatal("the memo-served copy's window-scoped tables are not decided as twins")
	}
	offered := map[string]bool{}
	for _, table := range contract.Offer() {
		offered[table.ObservationID] = true
	}
	tableTwins := 0
	for _, table := range contract.Choices() {
		_, twin := twins[table.ObservationID]
		if twin == offered[table.ObservationID] {
			t.Errorf("record and table decisions diverge for %s/%s: twin record=%t, offered table=%t", table.ObservationID, table.View, twin, offered[table.ObservationID])
		}
		if twin {
			tableTwins++
		}
	}
	if tableTwins == 0 {
		t.Fatal("fixture: no measurement table of the memo-served copy is a twin")
	}
	messages, tools := t12FinalizerRequest(t, ctx)
	check := answerRequestMeasurementTables(t12LedgerInput(ctx), []llm.Message{{Role: "user", Content: messages}}, tools)
	if len(check.Named) == 0 || len(check.ShownNotOffered) > 0 {
		t.Fatalf("B2 instrument at the entry: named %d table ids, %d shown but neither offered nor mapped: %v", len(check.Named), len(check.ShownNotOffered), check.ShownNotOffered)
	}
}

// §391 B1, counted: the handoff's native reference publication counts are the
// offered views'. Selecting the first witness, a later witness, or both of
// one typed identity whose offered view is only partly represented reports
// the same one selected view.
func TestT12HandoffPublicationCountsOneViewPerIdentity(t *testing.T) {
	dense := t12DenseIOPath(t)
	var want string
	for _, pick := range []string{"first", "later", "both"} {
		t.Run(pick, func(t *testing.T) {
			ctx, _ := hmc275IOContext(t, []string{dense, dense}, []map[string]any{{"time_start": 1.0, "time_end": 1.01}, {}})
			contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
			var witnesses []types.AnswerRuntimeMeasurementReceipt
			for _, table := range contract.Choices() {
				if strings.HasSuffix(table.ObservationID, "#io_activity:16") && table.View == types.RuntimeMeasurementDistribution {
					witnesses = append(witnesses, types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View})
				}
			}
			if len(witnesses) != 2 {
				t.Fatalf("fixture: %d witnesses of the IO distribution", len(witnesses))
			}
			if id, _ := contract.OfferedSelector(witnesses[1].ObservationID, witnesses[1].View); id != witnesses[0].ObservationID {
				t.Fatal("fixture: the two witnesses are not one typed identity")
			}
			selected := map[string][]types.AnswerRuntimeMeasurementReceipt{"first": witnesses[:1], "later": witnesses[1:], "both": witnesses}[pick]
			hmc282AcceptNativeNotes(t, ctx, selected)
			var got string
			for _, line := range strings.Split(dependencyObservationMessages(t, ctx.ShallowClone()), "\n") {
				if strings.HasPrefix(line, "Native reference publication: ") {
					got = line
				}
			}
			if !strings.Contains(got, " of 1 selected views are completely represented") {
				t.Fatalf("fixture or count: the offered view must be partly represented and counted once: %q", got)
			}
			if want == "" {
				want = got
			} else if got != want {
				t.Fatalf("a %s selection is counted differently from the first witness:\n got=%s\nwant=%s", pick, got, want)
			}
		})
	}
}

// §391 N7 at the agent's normalizer: an answer call whose blocks arrive as a
// JSON string is repaired, and the repaired subtree is checked against the
// dispatched schema (and, without one, the registry's) with a later witness's
// selector read as the offered one; the call's bytes keep the model's
// selector. A selector no witness has still fails the check.
func TestT12RepairedAnswerArgumentsCheckTwinSelectorsAsOffered(t *testing.T) {
	ctx, _ := hmc302MeasurementContext(t)
	witnesses := t12Witnesses(t, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract, "#scheduler_concurrency:1", types.RuntimeMeasurementMembers)
	if len(witnesses) != 3 {
		t.Fatalf("fixture: three witnessing calls, got %d", len(witnesses))
	}
	_, tools := t12FinalizerRequest(t, ctx)
	reg := toolpkg.NewRegistry()
	reg.Register(&toolpkg.EmitAnswerDocument{})
	reg.Register(&toolpkg.EmitAnswerDocumentPatch{})
	base := NewBaseAgent(types.AgentFinalizer, &Dependencies{Tools: reg,
		ToolParamCompatByAgent: map[types.AgentName]types.ToolParamCompatConfig{types.AgentFinalizer: {Mode: types.ToolParamCompatRepair}}}, nil)
	call := func(id string) llm.ToolCall {
		blocks, _ := json.Marshal([]any{
			map[string]any{"id": "summary", "kind": "summary", "text": "同一窗口的同一张表。"},
			map[string]any{"id": "members", "kind": "table", "runtime_measurement": map[string]any{"observation_id": id, "view": types.RuntimeMeasurementMembers}},
		})
		params, _ := json.Marshal(map[string]any{"blocks": string(blocks)})
		return llm.ToolCall{ID: "t12-n7", Name: "emit_answer_document", Params: params}
	}
	unknown := strings.Replace(witnesses[1].ObservationID, "#scheduler_concurrency:1", "#scheduler_concurrency:99", 1)
	paths := map[string]func(llm.ToolCall) llm.ToolCall{
		"dispatch": func(c llm.ToolCall) llm.ToolCall {
			return base.normalizeToolCallParamsWithContext(ctx, []llm.ToolCall{c}, tools)[0]
		},
		"registry": func(c llm.ToolCall) llm.ToolCall {
			schema, ok := base.toolParamSchemaFromRegistry(ctx, c.Name)
			if !ok {
				t.Fatalf("missing registry schema for %s", c.Name)
			}
			out, _ := base.normalizeToolCallParamsForSchema(ctx, c, schema)
			return out
		},
	}
	for name, normalize := range paths {
		for _, w := range witnesses {
			got := normalize(call(w.ObservationID))
			if got.ParamSchemaValidationError != "" {
				t.Errorf("%s: a repaired argument naming witness %s fails the check: %s", name, w.ObservationID, got.ParamSchemaValidationError)
			}
			if !strings.Contains(string(got.Params), `"blocks":[`) || !strings.Contains(string(got.Params), w.ObservationID) {
				t.Errorf("%s: the repair must keep the model's selector bytes: %s", name, got.Params)
			}
		}
		if got := normalize(call(unknown)); got.ParamSchemaValidationError == "" {
			t.Errorf("%s: a selector no witness has passed the check", name)
		}
	}
}

// §391 T2 (R-391-2 ③ N-8): building a finalizer request reads one twin
// decision for the whole request and closes that scope when the request is
// built, so the same context decides afresh afterwards.
func TestT12FinalizerRequestBuildClosesItsTwinDecisionScope(t *testing.T) {
	ctx, results := hmc302MeasurementContext(t)
	if len(types.TraceWindowTableRecordTwinsForAgentContext(ctx)) == 0 {
		t.Fatal("fixture: no repeated publication")
	}
	if prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil); prompt == "" {
		t.Fatal("no request was built")
	}
	// Only the first call stays: nothing repeats another publication.
	first := results[:1]
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: first, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(first, nil, nil)})
	if twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx); len(twins) != 0 {
		t.Fatalf("a built request left its twin decision open on the context: %v", twins)
	}
}

// §391 B1 (critic X1): a unit is printed with the offered selectors as its
// own copy. Its native reference and its support reference (as authored,
// surrounding spaces included) name the first witness; the unit it was given,
// and so any handoff it belongs to, keeps the explorer's own selectors.
func TestT12UnitPrintedWithOfferedSelectorsIsItsOwnCopy(t *testing.T) {
	later := "trace_query:publication-b#scheduler_concurrency:1"
	first := "trace_query:publication-a#scheduler_concurrency:1"
	unit := types.InvestigationInterpretationUnit{
		Text:        "unit",
		NativeRefs:  []types.InvestigationNativeRowReference{{ObservationID: later, View: types.RuntimeMeasurementSummary, RowIndices: []int{0}}},
		SupportRefs: []string{" " + later + " ", "trace_query:publication-c#other:1"},
	}
	got := investigationUnitWithOfferedSelectors(unit, map[string]string{later: first})
	if got.NativeRefs[0].ObservationID != first || got.NativeRefs[0].View != types.RuntimeMeasurementSummary || !reflect.DeepEqual(got.NativeRefs[0].RowIndices, []int{0}) {
		t.Fatalf("native reference not printed as the offered selector: %+v", got.NativeRefs)
	}
	if !reflect.DeepEqual(got.SupportRefs, []string{first, "trace_query:publication-c#other:1"}) {
		t.Fatalf("support references not printed as the offered selector: %q", got.SupportRefs)
	}
	if unit.NativeRefs[0].ObservationID != later || !reflect.DeepEqual(unit.SupportRefs, []string{" " + later + " ", "trace_query:publication-c#other:1"}) {
		t.Fatalf("the given unit changed: %+v %q", unit.NativeRefs, unit.SupportRefs)
	}
	if same := investigationUnitWithOfferedSelectors(unit, nil); !reflect.DeepEqual(same, unit) {
		t.Fatalf("no decision, no change: %+v", same)
	}
}
