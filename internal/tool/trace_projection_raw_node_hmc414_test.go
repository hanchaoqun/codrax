package tool

import (
	"slices"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC414RawNodeKeepsCompiledEvidenceBeforeDisplayFolds(t *testing.T) {
	node := func(id, merged string) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{EvidenceID: id, MergedEvidenceIDs: []string{merged}}
	}
	projection := types.TraceCausalProjection{
		PrimaryRootCauses: []types.TraceCausalProjectionNode{node(" main ", "original")},
		OnChainCauses:     []types.TraceCausalProjectionNode{node("main", "other"), node("chain", "waker")},
		BackgroundCauses:  []types.TraceCausalProjectionNode{node("", "background")},
	}
	for id, want := range map[string]string{"main": "original", " chain ": "waker", "unmatched": "display", "": "display"} {
		lead := node(id, "display")
		raw := runtimeTraceProjRawNode(projection, &lead)
		if !slices.Equal(raw.MergedEvidenceIDs, []string{want}) {
			t.Errorf("id %q: got %v, want [%s]", id, raw.MergedEvidenceIDs, want)
		}
	}
}
