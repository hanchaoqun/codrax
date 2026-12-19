package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The same subject, class and verdict occur at two different query widths.
// Neither the repair selector nor the renderer may lose the distinction.
func TestHMC441WorkReceiptWholeWindowRoles(t *testing.T) {
	path := hmc377PinnedCapture(t, hmc377Captures[0])
	start, end := 11343.248, 11343.310
	results := append(measuredFactPublicResultsHMC376(t, path, 64156, 11343.240, 11343.320), measuredFactPublicResultsHMC376(t, path, 64156, start, end)...)
	var obs []types.ObservationRecord
	for _, r := range results {
		obs = append(obs, r.Observations...)
	}
	ctx := tracePrincipalValueAuthorityTestContext("ele.crowdsource-64156", 64156, obs)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	rm := &ctx.AnalysisIR.RequestModel
	rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, RuntimeWorkRelationRequested: true}
	rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "11343.248 到 11343.310 秒"}
	if !rm.RuntimeArtifactScopeProfile.HasExplicitTimeWindows() {
		t.Fatal("missing validated time scope")
	}
	ctx.Mutable.SetRequestModel(*rm)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	c := view.RuntimeWorkRelationContract
	if !c.Active() {
		t.Fatal("work selection missing")
	}
	patch := tool.BuildAnswerDocumentPatchParametersFor(view)
	chooser := &finalizerRuntimeReceiptPatch{blockIDs: []string{"w"}}
	_, msg, choices := chooser.project(ctx, llm.ToolSchema{Name: "emit_answer_document_patch", Parameters: patch})
	for surface, raw := range map[string]string{"initial": string(tool.BuildAnswerDocumentParametersFor(view)), "patch": string(patch), "repair": msg.Content} {
		if !strings.Contains(raw, "supplementary query") || !strings.Contains(raw, "11343.24") || !strings.Contains(raw, "11343.32") {
			t.Errorf("%s: missing independent query scope (%d choices)", surface, len(choices))
		}
	}
	seen := map[int]bool{}
	for _, row := range c.Rows {
		m := row.SemanticSpanMeasurement()
		if m.MemberCount != 5 && m.MemberCount != 17 {
			continue
		}
		wide := m.MemberCount == 17
		if wide && row.MeasuredDurationMS != 6.789 || !wide && row.MeasuredDurationMS != 3.868 {
			t.Fatalf("wrong work amount %v", row)
		}
		receipt := &types.AnswerRuntimeWorkRelationReceipt{ObservationID: row.ObservationID, Conclusion: row.AllowedConclusions[0]}
		if !types.BindRuntimeWorkRelationReceipt(receipt, c) {
			t.Fatal("lost published choice")
		}
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "w", Kind: types.BlockSummary, Text: "启动", RuntimeWorkRelation: receipt}}}
		for lang, notice := range map[string]string{"zh": "补充查询", "en": "supplementary query"} {
			body := render.RenderAnswerDocument(doc, lang)
			if !strings.Contains(body, "ms") || strings.Contains(body, notice) != wide {
				t.Errorf("%s %d: %s", lang, m.MemberCount, body)
			}
		}
		seen[m.MemberCount] = true
	}
	if len(seen) != 2 {
		t.Fatalf("missing distinct work at both widths: %v, got %d choices", seen, len(c.Rows))
	}
}
