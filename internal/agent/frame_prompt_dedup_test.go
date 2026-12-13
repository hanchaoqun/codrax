package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/loginput"
	"github.com/hanchaoqun/codrax/internal/textfmt"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFramePromptReadReusesOnlyIdenticalAttachedRow(t *testing.T) {
	const row = `{"record_kind":"frame","side":"target","metric_kind":"jank","count":1,"thread_id":42,"start_ns":0,"end_ns":1000,"observation_id":"o","source_id":"s","frame_metrics":{"running":123}}`
	catalog, err := loginput.Prepare(t.Context(), []loginput.Input{{Name: "facts", Data: []byte(row)}}, loginput.Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &types.AgentContext{AttachedLogCatalog: catalog, Stage: types.StageExplore}
	fact, ok := catalog.PreparedFrameFact()
	if !ok {
		t.Fatal("missing complete saved record")
	}
	history := []llm.Message{{Role: "user", Content: "record_ref=" + fact.RecordRef + "\n" + row}}
	original := "[facts: showing lines 1-1 of 1 total]\n" + textfmt.LineGutter([]string{row}, 1) + "\nfeedback"
	result := &types.ToolResult{Success: true, ToolName: "read_file", Summary: original}
	got := toolHistorySummary(ctx, history, result)
	if strings.Contains(got, row) || !strings.Contains(got, fact.RecordRef) || !strings.HasSuffix(got, "\nfeedback") || result.Summary != original {
		t.Fatal("lost read coordinates, feedback or original record", got)
	}
	if toolHistorySummary(ctx, nil, result) != original {
		t.Fatal("dangling reference")
	}
	result.Summary = strings.TrimSuffix(original, "\nfeedback") + "\r"
	if got := toolHistorySummary(ctx, history, result); !strings.Contains(got, fact.RecordRef) || !strings.HasSuffix(got, "\r") {
		t.Fatal("CRLF attachment was not shared intact")
	}
	for _, changed := range []string{strings.Replace(original, "123", "124", 1), strings.Replace(original, row, row+" more", 1)} {
		result.Summary = changed
		if toolHistorySummary(ctx, history, result) != changed {
			t.Fatal("unequal row replaced")
		}
	}
}

func TestFramePromptKeepsOneFullUserRequest(t *testing.T) {
	const question = "核对目标帧 154619，保留原始测量口径。"
	ctx := &types.AgentContext{AgentName: types.AgentExplorer, Stage: types.StageExplore, Objective: question, Mutable: types.NewMutableState(question),
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{RuntimeQuestionProfile: &types.RuntimeQuestionProfile{FrameCausalityRequested: true}}},
	}
	assembler := DefaultPromptAssembler()
	messages := assembler.RenderMessages(assembler.AssembleContext(ctx, traceTeachingSkill(t, "explore-skill")))
	workflow := (&explorerEvaluator{}).buildExplicitRuntimeTracePathStartInstruction(ctx)
	count := strings.Count(workflow, question)
	for _, m := range messages {
		count += strings.Count(m.Content, question)
	}
	if count != 1 || strings.Contains(workflow, question) {
		t.Fatalf("expected one copy in the original request, got %d", count)
	}
}

func TestFramePromptUsesSharedWindowEvenWhenBudgetFits(t *testing.T) {
	ctx := &types.AgentContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{FrameCausalityRequested: true},
	}}}
	trace := answerDocDynamicTrace{ctx: ctx, promptBudget: &finalizerPromptBudget{DynamicAllocatedBytes: 10000}}
	parts := []finalizerEquivalentSection{{start: 1, end: 9, compact: "w1", unit: -1}}
	if got := trace.chooseForms("LexpandedR", parts); got != "Lw1R" || trace.promptBudget.EquivalentSavedBytes != 6 || trace.promptBudget.RepairFrameShortfallBytes != 0 {
		t.Fatalf("wrong equivalent form or budget: %s", got)
	}
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = nil
	if got := trace.chooseForms("LexpandedR", parts); got != "LexpandedR" {
		t.Fatal("changed unrelated request", got)
	}
}

func TestFramePromptInventoryKeepsEveryMarkerAndQuery(t *testing.T) {
	ctx := traceEventInventoryPublicContext(traceEventInventoryPublicResults(t, 20, "2"))
	ledger := answerDocObservationLedger(ctx)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{FrameCausalityRequested: true}
	for i := range ledger.Records {
		r := &ledger.Records[i]
		if r.EventSearchInventory == nil {
			continue
		}
		for _, marker := range []string{"ts=1 cpu=2 line=31", "ts=1.2 cpu=3 line=42", "ts=2 cpu=3 line=44"} {
			f := types.TraceIntegrityCaveatForm{Group: types.TraceIntegrityCaveatGroup{Kind: types.TraceIntegrityCaveatBlockedReasonFieldWithdrawn, SourcePath: "events"}, Lead: "withdrawn field ", MarkerText: marker, Source: " source=events", Tail: "; rest retained"}
			if strings.HasSuffix(marker, "44") {
				f.Locus = " local_line=4"
			}
			f.Text = f.Lead + f.MarkerText + f.Source + f.Locus + f.Tail
			r.TraceIntegrityCaveatForms = append(r.TraceIntegrityCaveatForms, f)
			r.EventSearchInventory.Caveats = append(r.EventSearchInventory.Caveats, f.Text)
		}
		r.EventSearchInventory.Caveats = append(r.EventSearchInventory.Caveats, "unbound note")
	}
	before, _ := json.Marshal(ledger)
	full, complete := renderAnswerDocTraceEventInventoryView(ledger)
	short, shortComplete := renderAnswerDocTraceEventInventoryPublicationViewWithIdentity(ledger, nil, nil, ctx)
	after, _ := json.Marshal(ledger)
	if string(before) != string(after) || !reflect.DeepEqual(complete, shortComplete) || len(short) >= len(full) {
		t.Fatal("lost inventory identity or savings")
	}
	want, got := traceEventInventoryPromptViews(t, full), traceEventInventoryPromptViews(t, short)
	if len(got) != 2 || len(want) != len(got) {
		t.Fatal("missing query receipts")
	}
	for i, v := range got {
		notes := v.Inventory.Caveats
		if !strings.Contains(strings.Join(notes, "\n"), "ts=1 cpu=2 line=31, ts=1.2 cpu=3 line=42 source=events") || !strings.Contains(notes[len(notes)-2], "line=44 source=events local_line=4") || notes[len(notes)-1] != "unbound note" {
			t.Fatal(notes)
		}
		v.Inventory.Caveats = want[i].Inventory.Caveats
		if !reflect.DeepEqual(v, want[i]) {
			t.Fatal("other inventory fields changed")
		}
	}
}
