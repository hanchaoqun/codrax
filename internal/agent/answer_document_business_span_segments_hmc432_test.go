package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC432BusinessSegmentsPublicHandoff(t *testing.T) {
	ctx := hmosBusinessIOFinalizerContext(t)
	var preview string
	for _, result := range ctx.Mutable.TurnAArtifacts().ToolResults {
		preview += result.Summary + "\n"
	}
	zh := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	ctx.Language, ctx.AnalysisIR.RequestModel.Language = "en", "en"
	en := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	for _, tc := range []struct{ marker, cuts string }{
		{"OpenDocument", "run[1,1.001) S[1.001,1.045) ready[1.045,1.046) run[1.046,1.05)"},
		{"LoadDocumentIndex", "run[1.0045,1.00901) S[1.00901,1.04001) ready[1.04001,1.04101) run[1.04101,1.0445)"},
	} {
		for face, content := range map[string]string{"preview": preview, "zh": zh, "en": en} {
			found := false
			for _, line := range strings.Split(content, "\n") {
				if strings.Contains(line, tc.marker) && strings.Contains(line, tc.cuts) &&
					(strings.Contains(line, "accounted") || strings.Contains(line, "已计量")) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s missing %s clipped segments beside totals: %s", face, tc.marker, tc.cuts)
			}
		}
	}
}

func TestHMC432BusinessSegmentsOptionalReceipt(t *testing.T) {
	ctx := hmosBusinessIOFinalizerContext(t)
	for _, result := range ctx.Mutable.TurnAArtifacts().ToolResults {
		for _, r := range result.Observations {
			if r.Predicate != types.TraceBusinessSpanPredicate || r.Object != "OpenDocument" {
				continue
			}
			key := types.TraceNoteKeyBusinessSpanSchedulerStates + "="
			raw := traceQueryObservationSupplementNoteValue(r, types.TraceNoteKeyBusinessSpanSchedulerStates)
			var base tracequery.TraceSpanSchedulerStates
			if err := json.Unmarshal([]byte(raw), &base); err != nil {
				t.Fatal(err)
			}
			old, _ := json.Marshal(base)
			for _, zh := range []bool{false, true} {
				full := answerDocBusinessSpanSchedulerMeaning(r, zh)
				legacy := r
				legacy.RichNotes = []string{types.TraceNoteKeySpanKind + "=sync", key + string(old)}
				fallback := answerDocBusinessSpanSchedulerMeaning(legacy, zh)
				if fallback == "" || !strings.Contains(full, "ready[1.045,1.046)") || len(full) > len(fallback) {
					t.Fatalf("segments missing or over legacy budget: %d > %d: %s", len(full), len(fallback), full)
				}
				for _, change := range []func(*types.ObservationRecord){
					func(x *types.ObservationRecord) { x.Span.LineStart++ },
					func(x *types.ObservationRecord) { x.Object += "other" },
					func(x *types.ObservationRecord) { x.SourceRef.QueryScopeID += "other" },
					func(x *types.ObservationRecord) { x.SourceRef.PayloadRef += "other" },
					func(x *types.ObservationRecord) { x.SourceRef.QueryTargetPID++ },
					func(x *types.ObservationRecord) {
						x.SourceRef.QueryLineRangeKnown = true
						x.SourceRef.QueryLineStart = 1
					},
					func(x *types.ObservationRecord) {
						x.RichNotes = []string{types.TraceNoteKeySpanKind + "=sync", key + raw, key + raw}
					},
					func(x *types.ObservationRecord) {
						x.RichNotes = []string{types.TraceNoteKeySpanKind + "=sync", key + raw, types.TraceNoteKeySpanKind + "=async"}
					},
					func(x *types.ObservationRecord) {
						x.RichNotes = []string{types.TraceNoteKeySpanKind + "=sync", key + strings.ReplaceAll(raw, "1.045", "1.044")}
					},
				} {
					mutated := r
					change(&mutated)
					if got := answerDocBusinessSpanSchedulerMeaning(mutated, zh); got != fallback {
						t.Errorf("invalid optional segments changed totals: %s", got)
					}
				}
			}
			return
		}
	}
	t.Fatal("missing public marker owner")
}
