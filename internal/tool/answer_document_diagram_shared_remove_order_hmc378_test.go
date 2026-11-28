package tool

// R-378-7 §6 (lane reb1d census of the diagram renderer files): when two
// same-carrier selector groups of one atomic diagram transaction both fail
// the shared body-removal check, the error names the group whose edits the
// model wrote first, never the one a walk of the group map met first. The
// error is the repair message the next request carries, so two identical
// transactions must return the same message.

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC378SharedBodyRemoveErrorNamesTheFirstGroupInEditOrder(t *testing.T) {
	remove := func(from, to string) emitAnswerDiagramEdgeEdit {
		return emitAnswerDiagramEdgeEdit{BlockID: "diag", Action: "remove", BodyOccurrence: 1,
			Match: &types.DiagramEdgeAnchor{FromNode: from, ToNode: to}}
	}
	for call := 0; call < 64; call++ {
		prev := atomicPatchTestDocument()
		patch := &types.AnswerDocumentV2Patch{UnchangedBlockIDs: []string{"summary"}}
		// The B->C group is written first; both groups fail the check.
		err := applyModelAuthoredDiagramAtomicEdits(prev, patch, []emitAnswerDiagramEdgeEdit{
			remove("B", "C"), remove("B", "C"), remove("A", "B"), remove("A", "B"),
		}, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "overlapping selectors require distinct live failure_ref values") {
			t.Fatalf("call %d: premise: both selector groups fail the shared removal check, got %v", call, err)
		}
		if !strings.HasPrefix(err.Error(), "diagram_edge_edits[0..1] ") || !strings.Contains(err.Error(), `carrier="diag\x00B\x00C"`) {
			t.Fatalf("call %d: error names another group than the first one written: %v", call, err)
		}
		if len(patch.ReplaceBlocks) != 0 {
			t.Fatalf("call %d: a rejected transaction changed the patch: %+v", call, patch.ReplaceBlocks)
		}
	}
}
