package tool

// R-378-7 §6 census (first-wins over a map range): when several visible
// runtime-temporal arrows disagree with their typed anchor counts, the repair
// message names the first one as the diagram body draws it, the same arrow on
// every call, never the one a map walk happens to meet first.

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/mermaidcompat"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC378TemporalAnchorCountIssueNamesTheFirstArrowOfTheBody(t *testing.T) {
	edges := []mermaidcompat.Edge{
		{From: "E", To: "F"}, {From: "C", To: "D"}, {From: "A", To: "B"}, {From: "A", To: "B"}, {From: "G", To: "H"},
	}
	anchors := []types.DiagramEdgeAnchor{
		{FromNode: "A", ToNode: "B", RelationKind: types.DiagramRelTemporal},
		{FromNode: "G", ToNode: "H", RelationKind: types.DiagramRelTemporal},
	}
	const want = "visible runtime-temporal arrow occurrence count=1 but temporal anchor count=0 for e->f"
	for call := 0; call < 64; call++ {
		if got := reportLocalRuntimeTemporalAnchorIssue(edges, anchors); got != want {
			t.Fatalf("call %d: %q, want %q", call, got, want)
		}
	}
}
