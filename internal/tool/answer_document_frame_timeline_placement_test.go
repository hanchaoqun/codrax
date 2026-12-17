package tool

import (
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameThreadTimelinesFollowNarrative(t *testing.T) {
	lead := types.AnswerBlock{ID: "lead", Kind: types.BlockSummary, Text: "The main thread slept for 109.435 ms."}
	issue := types.AnswerBlock{ID: "main_issue", Kind: types.BlockSection, Text: "The cause is unconfirmed."}
	impact := types.AnswerBlock{ID: "impact", Kind: types.BlockTable}
	first := types.AnswerBlock{ID: "state_table", Kind: types.BlockTable,
		RuntimeMeasurement: &types.AnswerRuntimeMeasurementReceipt{
			ObservationID: "trace_query:first#" + TraceThreadTimelinePredicate,
			View:          types.RuntimeMeasurementTimeline,
		}}
	second := first
	second.ID = "peer_state_table"
	second.RuntimeMeasurement = &types.AnswerRuntimeMeasurementReceipt{
		ObservationID: "trace_query:peer#" + TraceThreadTimelinePredicate,
		View:          types.RuntimeMeasurementTimeline,
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{lead, first, issue, second, impact}}
	want := []types.AnswerBlock{lead, issue, impact, first, second}
	for range 2 {
		moveFrameThreadTimelinesToDetails(doc)
		if !reflect.DeepEqual(doc.Blocks, want) {
			t.Fatalf("expected unchanged blocks with both timelines after the narrative, got %+v", doc.Blocks)
		}
	}
}
