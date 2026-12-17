package agent

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A reduced invariant check on the real compiler/recap, not a natural model
// call or trace parser test. Variable: the alpha-renaming of two opaque
// publication tokens; capture, query owners, target, times, measurement
// notes, slice order and published priority authority are held constant.
func TestHMC379OpaquePublicationRenamingPreservesPhysicalWakeupRecap(t *testing.T) {
	const target = "app-100"
	pub := [2]string{"trace_query:publication-" + strings.Repeat("a", 64), "trace_query:publication-" + strings.Repeat("b", 64)}
	trial := func(p [2]string) ([]types.TraceWakeupEdgeRoleAuthority, []string) {
		t.Helper()
		var records []types.ObservationRecord
		for i := 0; i < 9; i++ {
			q := i % 2
			ts := 1.0 + float64(i+1)/1000.0
			records = append(records, types.ObservationRecord{
				ID:     fmt.Sprintf("%s#wakeup_chain_edge:%d", p[q], i/2+1),
				Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", GroundingPolicy: types.ClaimGroundingHard,
				SourceRef: types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: "/reduced/same.ftrace", ToolCallID: fmt.Sprintf("trace_query[%d]", q)},
				// Match traceQueryTypedObservations: the native event is measured at one line/time.
				Span:       types.ObservationSpan{LineStart: 40 + i, LineEnd: 40 + i, StartTs: ts, EndTs: ts},
				ObservedAt: "2026-11-30T00:00:00Z",
				Predicate:  "wakeup_chain_edge", Subject: "worker-200", Object: target,
				RichNotes: []string{
					types.TraceNoteKeyWakeupTs + fmt.Sprintf("=1.%06d", (i+1)*1000),
					types.TraceNoteKeyWakerPriority + "=20/ohos_cfs", types.TraceNoteKeyWakeePriority + "=52/ohos_rt",
					types.TraceNoteKeyWakerPrioritySource + "=closed_range_stable", types.TraceNoteKeyWakeePriorityAuthority + "=exact_at_point",
					types.TraceNoteKeyWakerPriorityArtifactSource + "=artifact:0", types.TraceNoteKeyWakeePriorityArtifactSource + "=artifact:0",
					types.TraceNoteKeyPriorityRelation + "=lower_priority_waker", types.TraceNoteKeyPriorityRelationCaliber + "=closed_range_stable",
					types.TraceNoteKeyWakeupWakerCPU + "=2", types.TraceNoteKeyWakeupWakeeTargetCPU + "=1", types.TraceNoteKeyWakeupCPURelation + "=cross_cpu",
				},
			})
		}
		ctx := tracePrincipalValueAuthorityTestContext(target, 100, records)
		rm := &ctx.AnalysisIR.RequestModel
		rm.Intent = types.IntentExplain
		rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactDirectWaker}}
		ctx.Mutable.SetRequestModel(*rm)
		// Check native closure before testing which eight are selected.
		native := types.BuildTraceWakeupEdgeRoleAuthorities(types.ObservationLedger{Records: records}, rm)
		for i := range native {
			if native[i].PriorityRelation != "lower_priority_waker" || native[i].Wakee != target || native[i].Waker != "worker-200" {
				t.Fatalf("native endpoint or authority lost: %+v", native[i])
			}
			native[i].Scope, native[i].SourceRecordID = "", "" // the only renamed fields
		}
		sort.Slice(native, func(i, j int) bool { return native[i].WakeupTimestamp < native[j].WakeupTimestamp })
		if len(native) != 9 {
			t.Fatalf("need all nine native edges: got %d", len(native))
		}
		var shown []string
		recap := renderAnswerDocTracePrincipalValueAuthority(ctx)
		for _, row := range strings.Split(recap, "\n") {
			if !strings.HasPrefix(row, "- principal_wakeup_edge_roles:") {
				continue
			}
			for _, s := range p {
				row = strings.ReplaceAll(row, s, "same-publication-kind")
			}
			shown = append(shown, row)
		}
		if len(shown) != 8 || !strings.Contains(recap, "emitted=8; total=9; complete=false") {
			t.Fatalf("recap did not exercise its actual eight-row cap (shown %d): %s", len(shown), recap)
		}
		sort.Strings(shown) // invariance is about membership, not presentation order.
		return native, shown
	}
	a, b := trial(pub)
	c, d := trial([2]string{pub[1], pub[0]})
	if !reflect.DeepEqual(a, c) {
		t.Fatalf("invalid fixture: full physical authority changed")
	}
	if !reflect.DeepEqual(b, d) {
		delta := func(x, y []string) []string {
			seen := map[string]bool{}
			for _, row := range y {
				seen[row] = true
			}
			var out []string
			for _, row := range x {
				if !seen[row] {
					out = append(out, row)
				}
			}
			return out
		}
		t.Fatalf("9/9 complete native edges invariant, preview 8/9 in both; physical members changed under opaque publication renaming: original_only=%v renamed_only=%v", delta(b, d), delta(d, b))
	}
}
