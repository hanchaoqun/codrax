package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Changing time buckets keeps IO group values shareable but the two
// queries still have their own selection and inspection credentials.
func TestHMC430GroupedContentKeepsSelectorScope(t *testing.T) {
	ctx := queryMembersHMC402(t, "io_groups")
	ctx.AgentName, ctx.Stage = types.AgentExplorer, types.StageExplore
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	raw, _ := json.Marshal(map[string]any{
		"source": "path", "path": ctx.RuntimeArtifactPreflight.Artifacts[0].Source,
		"time_start": 1.0, "time_end": 1.01, "view": "window_stats", "bucket_ms": 1,
	})
	result, err := (&tool.TraceQuery{}).Execute(bus, raw)
	if err != nil || !result.Success {
		t.Fatalf("second query: %v %s", err, result.Summary)
	}
	ctx.Mutable.AppendDispatchToolResult(result)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: ctx.Mutable.DispatchToolResults()})
	choices := tool.RuntimeMemberSetChoices(bus)
	if len(choices) != 2 || choices[0].ObservationID == choices[1].ObservationID {
		t.Fatal("need both query identities", choices)
	}
	dist := choices[1]
	dist.View = types.RuntimeMeasurementDistribution
	raw, _ = json.Marshal(map[string]any{
		"confidence": "high", "reason": "Checked each scope.", "result_kind": "resolved",
		"runtime_measurement_member_sets": choices[:1],
		"native_fact_handoff":             map[string]any{"runtime_measurements": []types.AnswerRuntimeMeasurementReceipt{dist}, "interpretation_role": "independent_analysis", "interpretation": ""},
	})
	r, err := (&tool.EmitInvestigationComplete{}).Execute(bus, raw)
	if err != nil || !r.Success || !ctx.Mutable.IsInvestigationComplete() {
		t.Fatalf("completion: %v %s", err, r.Summary)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	before := string(hmc218CausalProjection(t, ctx))
	msg := dependencyObservationMessages(t, ctx.ShallowClone())
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Error("changed causal projection")
	}
	if strings.Contains(msg, "Selected during investigation for a requested member set:") || strings.Count(msg, investigationGroupScopeTeaching) != 1 {
		t.Error("duplicated the roster echo or lost shared guidance")
	}
	for i, c := range choices {
		for _, v := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
			scope, role := "detail_indices=0..3; subtotal_indices=none", ""
			if v == types.RuntimeMeasurementDistribution {
				scope = "detail_indices=0..3; subtotal_indices=4; subtotal_matches={\"4\":[0,2]}"
				if i == 1 {
					role = "inspection"
				}
			} else if i == 0 {
				role = "roster"
			}
			prefix := fmt.Sprintf("- observation_id=%q view=%q label=", c.ObservationID, v)
			line := finalMeasurementWindowLine(msg, prefix, "content_ref=measurement-content-")
			if !strings.Contains(line, "preview_omitted_rows=0") || !strings.Contains(line, scope) ||
				strings.Contains(line, "checked_as=") != (role != "") || role != "" && !strings.Contains(line, "checked_as="+role+";") {
				t.Errorf("query %d %s: expected %q with %q, got %s", i, v, scope, role, line)
			}
		}
	}
}

func TestHMC430GroupedNavigationUsesPublishedRows(t *testing.T) {
	ctx := queryMembersHMC402(t, "io_groups")
	r := tool.RuntimeMemberSetChoices(types.ToolBusContext(ctx, types.AgentExplorer))[0]
	r.View = types.RuntimeMeasurementDistribution
	if !types.BindRuntimeMeasurementReceipt(&r, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
		t.Fatal("missing grouped table")
	}
	table := *r.BoundTable
	key := investigationOfferedView{r.ObservationID, r.View}
	g := measurementGroupNavigation{roles: map[investigationOfferedView]string{key: "inspection"}, reuse: map[investigationOfferedView]string{key: "; pending"}}
	w := runtimeMeasurementContentWitness{key: "body", query: "query"}
	d := runtimeMeasurementContentDictionary{groups: g}
	notes := runtimeMeasurementNoteNavigation{}
	for _, p := range []*answerDocNativePresentationReceipt{{navigationBytes: nativePresentationNavigationByteLimit}, {presentationLimit: 1}} {
		var b strings.Builder
		if written, _, _ := d.write(&b, w, table, len(table.Rows), "", "", notes, p); written || strings.Contains(b.String(), "subtotal_matches") || g.reuse[key] == "" || len(d.bodies) != 0 {
			t.Fatal("omitted body published group matches or consumed pending scope", b.String())
		}
	}
	// An alias inherits the first, partial preview, not its own larger allowance.
	for _, count := range []int{1, len(table.Rows)} {
		var b strings.Builder
		written, rows, _ := d.write(&b, w, table, count, "", "", notes, &answerDocNativePresentationReceipt{})
		if !written || rows != 1 || !strings.Contains(b.String(), "checked_as=inspection") || strings.Contains(b.String(), "subtotal_matches") || g.reuse[key] != "" {
			t.Fatal("group navigation does not match actual preview", b.String())
		}
	}
}
