package agent

import (
	"github.com/hanchaoqun/codrax/internal/types"
	"testing"
)

func TestHMC416ComparisonOperandCannotHideIndependentFacts(t *testing.T) {
	ctx, _ := eventPublicationHMC240Context(t)
	ledger := answerDocObservationLedger(ctx)
	var carrier types.ObservationRecord
	for _, r := range ledger.Records {
		if len(r.TraceComparisonMeasurements) > 0 {
			carrier = r
			break
		}
	}
	if carrier.ID == "" || !carrier.IsTraceComparisonEnvelope() {
		t.Fatalf("no pure comparison carrier %+v", carrier)
	}
	var pub answerDocNativePresentationReceipt
	renderAnswerDocTraceEventInventoryPublicationViewWithPublication(ledger, nil, &pub, &ctx.AnalysisIR.RequestModel)
	for _, mode := range []string{"plain", "supplement", "capacity", "extra_note", "independent", "source", "comparison", "empty", "modified", "alone"} {
		t.Run(mode, func(t *testing.T) {
			local := ctx.ShallowClone()
			ir := *ctx.AnalysisIR
			local.AnalysisIR = &ir
			copyLedger := ledger
			copyLedger.Records = nil
			for _, r := range ledger.Records {
				if r.ID != carrier.ID && mode != "alone" {
					copyLedger.Records = append(copyLedger.Records, r)
				}
			}
			rows := []types.ObservationRecord{carrier}
			switch mode {
			case "supplement":
				rows[0].SystemSupplement = true
			case "capacity", "extra_note":
				types.StampTraceQueryCallCapacityTruncated(rows)
				if mode == "extra_note" {
					rows[0].RichNotes = append(rows[0].RichNotes, types.TraceQueryCallCapacityStampNote)
				}
			case "independent":
				rows[0].Summary = "Separate evidence"
			case "source":
				rows[0].SourceRef.QueryScopeID = ""
			case "comparison":
				ir.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{Comparison: &types.RuntimeArtifactComparisonScope{}}
			case "empty":
				rows[0].TraceComparisonMeasurements = nil
			case "modified":
				rows[0].Value = "1"
			}
			copyLedger.Records = append(copyLedger.Records, rows[0])
			local.FinalizerPromptLedger = &copyLedger
			pure := mode == "plain" || mode == "supplement" || mode == "capacity" || mode == "alone" || mode == "comparison"
			visible := false
			for _, r := range answerDocObservationPresentationCandidates(local, copyLedger) {
				if r.ID == carrier.ID {
					visible = true
				}
			}
			if visible == pure {
				t.Errorf("carrier visibility: %v", visible)
			}
			if got := pub.completeFor(local); got != (pure && mode != "alone" && mode != "comparison") {
				t.Fatalf("publication=%v", got)
			}
		})
	}
}
