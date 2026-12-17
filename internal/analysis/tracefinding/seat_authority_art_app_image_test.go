package tracefinding

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestARTAppImageUpdateFrameQualifierNeedsSeparateLink(t *testing.T) {
	node := types.TraceCausalProjectionNode{TypeToken: types.TraceARTAppImageUpdateCPU, Causality: "self_deterministic", EvidenceID: "E1"}
	authority := SeatFrameCausalityAuthority{Applicable: true, Index: SeatFrameCausalityIndex{"E1": false}}
	if got := authority.NodeQualifier(node); got != types.TraceCausalQualifierFrameUnproven {
		t.Fatalf("ART Running alone did not establish frame causality, got %q", got)
	}
	if got := (SeatFrameCausalityAuthority{}).NodeQualifier(node); got != types.TraceCausalQualifierNotApplicable {
		t.Fatalf("an ordinary thread-window request has no frame qualifier, got %q", got)
	}
	node.Causality = "proven"
	if got := authority.NodeQualifier(node); got != types.TraceCausalQualifierProven {
		t.Fatalf("the explicit frame-causing evidence was lost, got %q", got)
	}
}
