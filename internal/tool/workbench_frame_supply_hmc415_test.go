package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC415FrameSupplyOverlapScopeAndIdentity(t *testing.T) {
	side := types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{ID: 42, TID: 7, StartNS: 1, EndNS: 4000001},
		Facts: map[string]json.RawMessage{"original_frame_supply": json.RawMessage(`{"window":{"start_ns":1,"end_ns":4000001},"observations":[
		{"thread_id":7,"root_cause_id":"kernel_irq_running_overlap","impact_duration_ns":1700000,"root_cause":"idle","evidence_details":"idle"},
		{"thread_id":7,"root_cause_id":"cpu_affinity_capacity_restriction","impact_duration_ns":1000000},
		{"thread_id":7,"root_cause_id":"cpu_higher_capacity_occupied","impact_duration_ns":2000000},
		{"thread_id":7,"root_cause_id":"cpu_not_migrated_to_higher_capacity","impact_duration_ns":4000001},
		{"thread_id":7,"root_cause_id":"future","impact_duration_ns":30}
	]}`)}}
	f := &types.WorkbenchFrameResult{Target: side}
	f.Selection.Target.Verified = true
	for _, zh := range []bool{true, false} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: "CPU"}}}
		if err := checkWorkbenchFrameAnswer(doc, f, nil); err != nil {
			t.Fatalf("a measured overlap must not require an author keyword: %v", err)
		}
		retainPairedFrameLead(doc, f, zh)
		retainPairedFrameLead(doc, f, zh)
		got := doc.Blocks[0].Text
		for _, id := range []string{types.TraceIRQRunningOverlap, types.TraceCapacityRestrictedRunning, types.TraceHigherCapacityOccupied} {
			if strings.Count(got, types.TraceSemanticWorkLabel(id, zh)) != 1 {
				t.Fatal(got)
			}
		}
		for _, bad := range []string{"idle", "future", types.TraceSemanticWorkLabel(types.TraceHigherCapacityIdle, zh)} {
			if strings.Contains(got, bad) {
				t.Fatal(got)
			}
		}
		if strings.Count(got, "1.700 ms") != 1 {
			t.Fatal(got)
		}
	}
	f.Baseline = &side
	f.Selection.Baseline = &types.WorkbenchFrameIdentity{}
	if len(frameSupplyStatements(f)) != 3 {
		t.Fatal("unverified baseline")
	}
	f.Selection.Baseline.Verified = true
	f.Target.Window = &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 2, EndNS: 4000001}}
	if got := frameSupplyStatements(f); len(got) != 3 || got[0].target {
		t.Fatal(got)
	}
	f.Target.OriginalJankWindow = &types.WorkbenchOriginalJankWindow{Window: types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 1, EndNS: 4000001}}}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Text: "CPU"}}}
	retainPairedFrameLead(doc, f, true)
	if got := doc.Blocks[0].Text; strings.Count(got, "目标帧 42") != 3 || strings.Count(got, "参考帧 42") != 3 {
		t.Fatal(got)
	}
}
