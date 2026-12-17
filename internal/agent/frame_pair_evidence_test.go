package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestPairedFrameEvidenceOnlyOrdinaryBoundPair(t *testing.T) {
	ctx := traceRootCauseTestContext("compare frames")
	rm := &ctx.AnalysisIR.RequestModel
	side := func(s string) types.RuntimeArtifactComparisonSide {
		return types.RuntimeArtifactComparisonSide{Path: s, RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: s}}
	}
	rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{Comparison: &types.RuntimeArtifactComparisonScope{Baseline: side("a"), Current: side("b")}}
	ctx.Mutable.SetRequestModel(*rm)
	if pairedFrameEvidenceRequest(ctx) {
		t.Fatal("an artifact comparison alone is not a frame pair")
	}
	rm.NativeFrameSelection = &types.NativeFrameSelection{Pair: &types.TraceFramePair{Baseline: types.TraceFrameAnchor{ID: 11}, Current: types.TraceFrameAnchor{ID: 12}}}
	ctx.Mutable.SetRequestModel(*rm)
	if !pairedFrameEvidenceRequest(ctx) {
		t.Fatal("pair was not recognized")
	}
	ctx.EmitStageRetryAttempt = 1
	if pairedFrameEvidenceRequest(ctx) {
		t.Fatal("forced emit retry cannot read pages")
	}
}

func TestPairFrameSharedRowIsNotSharedAuthority(t *testing.T) {
	row := "- same numeric total; independent clocks; " + strings.Repeat("shared text ", 20) + "\n"
	a := "### Current\n" + row + "subject=thread-A\n"
	b := "### Baseline\n" + row + "subject=thread-B\n"
	raw := "request\n" + a + "other unit\n" + b
	units := []DynamicContextUnit{{Unit: "observation_ledger", Text: a}, {Unit: "runtime_trace_final_decision_boundary", Text: b}}
	p := &finalizerPromptBudget{DynamicPublishedBytes: len(raw), plannedMessageBytes: len(raw) + 4, RequestAllocationBytes: 700000}
	e := &answerDocumentEvaluator{promptBudget: p, dynamicUnits: units}
	got := e.planPairEvidence(raw, 300)
	if strings.Count(got, row) != 1 || !strings.Contains(got, "### Baseline\n[=R1]\nsubject=thread-B") || !strings.Contains(got, "### Current\n[R1] ") || p.frameReview != nil || len(raw)-len(got) != p.EquivalentSavedBytes {
		t.Fatal(got)
	}
}

func TestPairFramePressureReadAndRestore(t *testing.T) {
	var rows strings.Builder
	for i := 0; i < 155; i++ {
		fmt.Fprintf(&rows, "- `Q%d#cpu`: origin=`runtime_artifact`; role=`supporting_coverage`; claim=\"cpu-%d\"; summary=%s\n", i, i, strings.Repeat("来源", 110))
	}
	ledger := rows.String()
	decision := "### Target\n- rank=#1; measured=12ms; attribution=unproven\n"
	boundary := "### Baseline\n- counterevidence: only 3ms, causality unproven\n"
	raw := "user question\n" + decision + "comparison: target minus baseline\n" + ledger + boundary + "footer"
	units := []DynamicContextUnit{{Unit: "runtime_trace_decision_handoff", Text: decision}, {Unit: "observation_ledger", Text: ledger}, {Unit: "runtime_trace_final_decision_boundary", Text: boundary}}
	for _, limit := range []int{0, 60000} {
		p := &finalizerPromptBudget{Policy: types.FinalizerRequestByteEnforce, frameReadLimit: limit, DynamicPublishedBytes: len(raw), plannedMessageBytes: len(raw) + 4, RequestAllocationBytes: 52000}
		e := &answerDocumentEvaluator{promptBudget: p, dynamicUnits: append([]DynamicContextUnit(nil), units...)}
		got := e.planPairEvidence(raw, 2048)
		if limit == 0 {
			if got != raw || p.frameReview != nil {
				t.Fatal("lost original without a read slot")
			}
			continue
		}
		for _, key := range []string{decision, boundary, "comparison: target minus baseline", "cpu-154", "footer"} {
			if !strings.Contains(got, key) {
				t.Fatalf("lost %q", key)
			}
		}
		r := p.frameReview
		if r == nil || p.PairPageCount < 3 || !json.Valid(r.readSchema().Parameters) {
			t.Fatal("no usable page index")
		}
		var restored strings.Builder
		for id := 1; id <= p.PairPageCount; id++ {
			call := llm.ToolCall{ID: "call", Name: readFrameEvidence.Name, Params: json.RawMessage(fmt.Sprintf(`{"pages":[%d]}`, id))}
			result := r.read(&call)
			if !strings.HasPrefix(result, fmt.Sprintf("\n[P%d ", id)) || result != r.read(&call) {
				t.Fatal("unstable page", id)
			}
			_, body, _ := strings.Cut(result, "]\n")
			restored.WriteString(body)
			bytes := llm.EstimateRequestBytes([]llm.Message{{Role: "user", Content: got}, {Role: "assistant", ToolCalls: []llm.ToolCall{call}}, {Role: "tool", ToolCallID: call.ID, Content: result}}, []llm.ToolSchema{r.readSchema()}) + 2048
			if bytes > p.RequestAllocationBytes || len(result) > limit {
				t.Fatalf("page %d over budget: %d", id, bytes)
			}
		}
		if restored.String() != decision+ledger+boundary || p.DynamicPublishedBytes != len(got) || p.PairPageSavedBytes != len(raw)-len(got) {
			t.Fatal("page lost data or accounting drifted")
		}
		for _, args := range []string{`{}`, `{"pages":[0]}`, `{"pages":[1,1]}`, `{"pages":[99999]}`} {
			if got := r.read(&llm.ToolCall{Params: json.RawMessage(args)}); !strings.Contains(got, "No evidence returned") {
				t.Fatal(got)
			}
		}
	}
}

func TestPairFrameCompactIndexRequiresReadableOriginal(t *testing.T) {
	// Both sides, the ranking decision and the limiting observation survive
	// even when the detailed previews would consume the entire read budget.
	var ledger strings.Builder
	ledger.WriteString("## Observation Ledger\n")
	for i := 0; i < 160; i++ {
		fmt.Fprintf(&ledger, "- thread_account={\"thread\":{\"pid\":%d},\"states\":{\"coverage\":\"partial\"},\"detail\":\"%s\"}\n", i, strings.Repeat("e", 280))
	}
	handoff := "### target\n- selected_window=0..15\n- rank=#1; effective_attribution=7ms\n### baseline\n- selected_window=10..29\n"
	boundary := "## Limits\n- subject=current; counterevidence=shared clock unproven\n"
	raw := handoff + ledger.String() + boundary
	for _, budget := range []int{16500, 9000} {
		p := &finalizerPromptBudget{frameReadLimit: 30000, RequestAllocationBytes: budget, plannedMessageBytes: len(raw) + 4, DynamicPublishedBytes: len(raw)}
		e := &answerDocumentEvaluator{promptBudget: p, dynamicUnits: []DynamicContextUnit{{Unit: "runtime_trace_decision_handoff", Text: handoff}, {Unit: "observation_ledger", Text: ledger.String()}, {Unit: "runtime_trace_final_decision_boundary", Text: boundary}}}
		got := e.planPairEvidence(raw, 512)
		if budget == 9000 {
			if got != raw || p.frameReview != nil {
				t.Fatal("published a digest with unreachable originals")
			}
			continue
		}
		if !strings.Contains(got, handoff) || !strings.Contains(got, boundary) || !strings.Contains(got, "incl. thread_account") || p.frameReview == nil {
			t.Fatalf("lost anchors or page topics, request bytes=%d", len(got))
		}
		if p.frameReview.pair.maxRead != 1 {
			t.Fatal("overcommitted page allowance")
		}
		if got := p.frameReview.read(&llm.ToolCall{Params: json.RawMessage(`{"pages":[1,2]}`)}); !strings.Contains(got, "No evidence returned") {
			t.Fatal("accepted an oversized page batch")
		}
	}
}

func TestPairFramePagesKeepCandidateContractIntact(t *testing.T) {
	contract := "```json\n{\"window_contexts\":{\"w1\":{\"scope\":\"current\"}}}\n```"
	raw := "### target\n" + contract
	parts := []pairEvidenceUnit{{name: dynamicUnitRuntimeTraceDecisionHandoff.ID, raw: raw}}
	for _, indexOnly := range []bool{false, true} {
		view, pages := renderPairEvidence(parts, nil, len(contract), indexOnly)
		if len(pages.pages) != 2 || !strings.Contains(view[0], contract) || !strings.HasSuffix(pages.pages[1], contract) {
			t.Fatal("page marker split a candidate contract")
		}
	}
}

func TestPairFrameScopedSummaryPatch(t *testing.T) {
	ctx := traceRootCauseTestContext("compare frames")
	rm := &ctx.AnalysisIR.RequestModel
	side := func(s string) types.RuntimeArtifactComparisonSide {
		return types.RuntimeArtifactComparisonSide{Path: s, RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: s}}
	}
	rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{Comparison: &types.RuntimeArtifactComparisonScope{Baseline: side("a"), Current: side("b")}}
	rm.NativeFrameSelection = &types.NativeFrameSelection{Pair: &types.TraceFramePair{Baseline: types.TraceFrameAnchor{ID: 1}, Current: types.TraceFrameAnchor{ID: 2}}}
	ctx.Mutable.SetRequestModel(*rm)
	call := llm.ToolCall{Name: "emit_answer_document", Params: json.RawMessage(`{"blocks":[{"id":"other","kind":"section","text":"large unseen evidence"},{"id":"lead","kind":"summary","text":"sleep 9 ms","surface_role":"principal"}]}`)}
	r := types.ToolResult{ToolName: call.Name, Repair: &types.ToolRepair{Code: "paired_frame_evidence", Fields: []string{"summary.text"}, Metadata: map[string]string{"[[metric:frame.s_sleep]]": "整帧主线程睡眠+5.000 ms"}}}
	p := newFrameCaliberPatch(ctx, call, r)
	if p == nil || p.schema.Name != "emit_answer_document_patch" || strings.Contains(p.message.Content, "unseen") || !strings.Contains(p.message.Content, "[[metric:frame.s_sleep]]") {
		t.Fatal(p)
	}
	out := string(p.expand(json.RawMessage(`{"text":"等待增加。","metrics":["[[metric:frame.s_sleep]]"]}`)))
	if !strings.Contains(out, `"replace_blocks"`) || !strings.Contains(out, `"surface_role":"principal"`) || strings.Contains(out, "unseen") || strings.Contains(out, "9 ms") || !strings.Contains(out, "等待增加（[[metric:frame.s_sleep]]）。") {
		t.Fatal(out)
	}
}
