package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Check the first writing request and semantic review separately. Finding a
// number in a different group's line or in a hidden payload isn't a handoff.
func TestIOEndpointPopulationsReachSameGroupInWritingAndReview(t *testing.T) {
	ctx, _, native := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	if native == nil || native.GroupCount != 4 {
		t.Fatal("fixture must exercise the multi-domain public query")
	}
	ctx.AnalysisIR.RequestModel.RuntimeTargets = nil
	ledger := answerDocObservationLedger(ctx)
	first := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	review := types.ProjectObservationPromptRecords(ledger.Records, &ctx.AnalysisIR.RequestModel, nil, types.SemanticReviewObservationPromptProjectionOptions(types.ObservationPromptRecordLimit))
	seen := 0
	for _, row := range ledger.Records {
		if row.Predicate != "io_inflight" || !strings.Contains(strings.Join(row.RichNotes, "\n"), "endpoint_family=block_rq dev=8,0 op=R ") {
			continue
		}
		seen++
		var semantic string
		for _, projection := range review {
			if projection.ID == row.ID {
				semantic = projection.Summary + " " + strings.Join(projection.Notes, " ")
			}
		}
		for name, line := range map[string]string{"first": ioInFlightPublicAllPromptRows(first, row.ID), "review": semantic} {
			for _, fact := range []string{"范围内发起=6", "paired_starts_in_window=3", "paired_completions_in_window=2", "paired_both_in_window=1"} {
				if !strings.Contains(line, fact) {
					t.Errorf("%s did not deliver %q on the source group's own observation", name, fact)
				}
			}
		}
		start, end := 1.002, 1.004
		ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile.TimeStart = &start
		ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile.TimeEnd = &end
		narrow := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
		if ioInFlightPublicAllPromptRows(narrow, row.ID) != "" {
			t.Fatal("the original group's counts were reused for a narrower query")
		}
	}
	if seen != 1 {
		t.Fatalf("expected one physical RQ read group for device 8,0, got %d", seen)
	}
}
