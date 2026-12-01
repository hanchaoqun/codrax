package tool

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// trace_root_cause_omitted_selector_note_test.go — colleague B1548 residual
// (colleague_merge_audit §40.59): the one selector shape that is neither
// rejected nor inherited — the model NEVER submits `trace_root_causes` while
// the contract offers a non-empty selectable roster — used to be silent on
// the accepted emit, and the customer's default root-cause JSON then
// reported "never selected" although the long answer named candidates.
// Omission stays a legitimate model choice (no typed outcome, no retry
// round): the accepted result carries ONE plain Summary line naming the
// selectable ids and the repair route.

func emitAnswerDocumentForNoteTest(t *testing.T, ctx *types.BusContext, payload map[string]any) types.ToolResult {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	result, err := executeAnswerDocumentV2("emit_answer_document", ctx, raw, time.Now())
	if err != nil || !result.Success {
		t.Fatalf("emit failed: result=%+v err=%v", result, err)
	}
	return result
}

func TestKnownFrameFirstAnswerIncludesRootCauseDecision(t *testing.T) {
	start, end := 1.0, 2.0
	m := types.NewMutableState("analyze the frame on thread 42 between 1 and 2 seconds")
	m.SetRequestModel(types.RequestModel{
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true},
		RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
			TimeStart: &start, TimeEnd: &end, SourceQuote: "between 1 and 2 seconds"},
		RuntimeTargetProfile: &types.RuntimeTargetProfile{Declaration: types.RuntimeTargetDeclarationNamedTarget, SourceQuote: "thread 42"},
		RuntimeTargets:       []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: 42, Source: "user_explicit"}},
	})
	m.SetTraceFindingContract(testSelectableTraceRootCauseContract())
	ctx := &types.AgentContext{Mutable: m}
	requires := func(raw json.RawMessage, field string) bool {
		t.Helper()
		var schema struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatal(err)
		}
		for _, name := range schema.Required {
			if name == field {
				return true
			}
		}
		return false
	}
	if !requires((&EmitAnswerDocument{}).ParametersFor(ctx), "trace_root_causes") ||
		!requires((&EmitAnswerDocumentPatch{}).ParametersFor(ctx), "replace_trace_root_causes") {
		t.Fatal("known frame did not request a decision with the initial answer and its repair")
	}
	emitAnswerDocumentForNoteTest(t, &types.BusContext{Mutable: m}, map[string]any{
		"blocks": []map[string]any{{"id": "summary", "kind": "summary", "text": "answer with a grounded decision"}},
		"trace_root_causes": map[string]any{"schema_version": 2,
			"root_causes": []map[string]any{{"candidate_id": "candidate-sched"}}},
	})
	if report := m.TraceRootCauseReport(); report == nil || len(report.RootCauses) != 1 {
		t.Fatal("accepted first document did not preserve the bound selection")
	}
	if requires((&EmitAnswerDocumentPatch{}).ParametersFor(ctx), "replace_trace_root_causes") {
		t.Fatal("a prose-only repair must be able to inherit the accepted selection")
	}
}

func TestEmitAnswerDocumentOmittedSelectorWithSelectableRosterNotesOnce(t *testing.T) {
	mutable := types.NewMutableState("analyze trace root cause")
	mutable.SetTraceFindingContract(testSelectableTraceRootCauseContract())
	ctx := &types.BusContext{Mutable: mutable}
	result := emitAnswerDocumentForNoteTest(t, ctx, map[string]any{
		"blocks": []map[string]any{{"id": "summary", "kind": "summary", "text": "answer without a selection"}},
	})
	want := "trace_root_causes omitted: the run's default root-cause JSON will report no model selection while 1 selectable candidate_id value(s) remain (candidate-sched)"
	if !strings.Contains(result.Summary, want) {
		t.Fatalf("accepted emit that omits the selector beside a selectable roster must carry the advisory note:\n%s", result.Summary)
	}
	if strings.Count(result.Summary, "trace_root_causes omitted:") != 1 {
		t.Fatalf("the note must ride exactly once:\n%s", result.Summary)
	}
	// HMC377 R-377-5 (one route source): the note on an accepted result names
	// no submission route — the optional follow-up that may still carry a
	// selection offers the patch tool alone and teaches its own route.
	for _, route := range []string{"full re-emit", "emit_answer_document_patch", "replace_trace_root_causes", "next emit"} {
		if strings.Contains(result.Summary, route) {
			t.Fatalf("the omission note must not name a submission route (%q):\n%s", route, result.Summary)
		}
	}
	if len(result.OptionalCarrierOutcomes) != 0 {
		t.Fatalf("omission is a legitimate choice — no typed outcome may be minted: %+v", result.OptionalCarrierOutcomes)
	}
	if mutable.TraceRootCauseReport() != nil || mutable.PendingTraceRootCauseReport() != nil {
		t.Fatalf("the note must not mint or stage a report")
	}
	// The next full re-emit that still omits the selector notes again (one
	// per call — the ledger is per call), still without a typed row.
	again := emitAnswerDocumentForNoteTest(t, ctx, map[string]any{
		"blocks": []map[string]any{{"id": "summary", "kind": "summary", "text": "revised answer without a selection"}},
	})
	if strings.Count(again.Summary, "trace_root_causes omitted:") != 1 || len(again.OptionalCarrierOutcomes) != 0 {
		t.Fatalf("re-emit without a selection must note once and mint nothing:\n%s\n%+v", again.Summary, again.OptionalCarrierOutcomes)
	}
	for _, internal := range []string{"OptionalCarrierOutcome", "reason_code", "valid_model_root_cause_selection_unavailable", "sidecar", ".json"} {
		if strings.Contains(again.Summary, internal) {
			t.Fatalf("the model-facing note leaks an internal identifier %q:\n%s", internal, again.Summary)
		}
	}
}

func TestEmitAnswerDocumentOmittedSelectorNoteNegativeArms(t *testing.T) {
	blocks := []map[string]any{{"id": "summary", "kind": "summary", "text": "answer"}}
	noSelectable := testSelectableTraceRootCauseContract()
	noSelectable.Candidates[0].Decision.Magnitude.Unit = "count"
	disabled := testSelectableTraceRootCauseContract()
	disabled.RootCauseReportEnabled = false
	cases := []struct {
		name    string
		prepare func(m *types.MutableState)
		payload map[string]any
	}{
		{"contract disabled", func(m *types.MutableState) { m.SetTraceFindingContract(disabled) }, map[string]any{"blocks": blocks}},
		{"zero selectable candidates", func(m *types.MutableState) { m.SetTraceFindingContract(noSelectable) }, map[string]any{"blocks": blocks}},
		{"no contract", func(m *types.MutableState) {}, map[string]any{"blocks": blocks}},
		{"staged valid selection inherited", func(m *types.MutableState) {
			m.SetTraceFindingContract(testSelectableTraceRootCauseContract())
			m.SetPendingTraceRootCauseReport(&types.TraceRootCauseReportV2{SchemaVersion: types.TraceRootCauseReportSchemaVersion})
		}, map[string]any{"blocks": blocks}},
		{"explicit empty selection withdraws", func(m *types.MutableState) { m.SetTraceFindingContract(testSelectableTraceRootCauseContract()) }, map[string]any{
			"blocks": blocks,
			"trace_root_causes": map[string]any{
				"schema_version": types.TraceRootCauseReportSchemaVersion,
				"root_causes":    []map[string]any{},
			},
		}},
		{"valid selection submitted", func(m *types.MutableState) { m.SetTraceFindingContract(testSelectableTraceRootCauseContract()) }, map[string]any{
			"blocks": blocks,
			"trace_root_causes": map[string]any{
				"schema_version": types.TraceRootCauseReportSchemaVersion,
				"root_causes":    []map[string]any{{"candidate_id": "candidate-sched"}},
			},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mutable := types.NewMutableState("analyze trace root cause")
			tc.prepare(mutable)
			ctx := &types.BusContext{Mutable: mutable}
			result := emitAnswerDocumentForNoteTest(t, ctx, tc.payload)
			if strings.Contains(result.Summary, "omitted: the run's default root-cause JSON") {
				t.Fatalf("no advisory note may ride in this shape:\n%s", result.Summary)
			}
		})
	}
	// Accepted report present: a later emit/patch that omits the selector
	// inherits it (§40.29.1 ★17) — no note either.
	mutable := types.NewMutableState("analyze trace root cause")
	mutable.SetTraceFindingContract(testSelectableTraceRootCauseContract())
	ctx := &types.BusContext{Mutable: mutable}
	emitAnswerDocumentForNoteTest(t, ctx, map[string]any{
		"blocks": blocks,
		"trace_root_causes": map[string]any{
			"schema_version": types.TraceRootCauseReportSchemaVersion,
			"root_causes":    []map[string]any{{"candidate_id": "candidate-sched"}},
		},
	})
	result := emitAnswerDocumentForNoteTest(t, ctx, map[string]any{"blocks": blocks})
	if strings.Contains(result.Summary, "omitted: the run's default root-cause JSON") {
		t.Fatalf("an inherited accepted report must not be reported as omitted:\n%s", result.Summary)
	}
}

// The teaching is single-source (schema description == selector context,
// pinned in internal/agent): the omission-with-roster behaviour the note
// implements must be promised there too, so the model is never surprised.
func TestTraceRootCauseSelectorTeachingPromisesTheOmissionNote(t *testing.T) {
	teaching := types.TraceRootCauseSelectorOutcomeTeaching()
	if !strings.Contains(teaching, "With no accepted or staged selection, omission is accepted as your choice and the tool result notes that the report will carry no model selection.") {
		t.Fatalf("selector teaching must promise the omission note: %q", teaching)
	}
}
