package tool

// R-378-7 §6 census (lane reb1d, a site its first census missed: the Trace
// causal projection renderer): the raw-state copies folded into one merged
// seat (the legacy member arm of the same-segment mirror fold) are registered
// in the evidence index in one fixed order — the order the copies stand in
// the projection — so every render numbers them the same way. The fold
// collected them through a map (raw index -> keeper index); the walk of that
// map decided which copy became E4, E5 and E6.

import (
	"fmt"
	"reflect"
	"testing"
)

func TestHMC378FoldedMirrorPeersTakeTheirEvidenceNumbersInProjectionOrder(t *testing.T) {
	// smr1D1S2Projection: the merged ×3 sleep seat (lines 100-900) absorbs the
	// raw copies at lines 200, 400 and 600, in that projection order.
	want := []string{"E4=lines=200-250", "E5=lines=400-450", "E6=lines=600-650"}
	for call := 0; call < 64; call++ {
		evidence := newRuntimeTraceCausalProjectionEvidenceIndex()
		model := buildRuntimeTraceProjTreeModel(smr1D1S2Projection(), evidence, true)
		peers := 0
		for _, row := range model.SelfRows {
			peers += len(row.SameSegMirrorPeers)
		}
		if peers != 3 || len(evidence.order) != 6 {
			t.Fatalf("call %d: premise: three raw copies fold as mirror peers into six evidence entries, got %d peers, %d entries", call, peers, len(evidence.order))
		}
		var got []string
		for _, entry := range evidence.order[3:] {
			got = append(got, fmt.Sprintf("%s=%s", entry.ID, entry.Ref))
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("call %d: mirror peers registered as %v, want %v", call, got, want)
		}
	}
}
