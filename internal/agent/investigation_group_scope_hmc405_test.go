package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC405GroupScopePublicDelivery(t *testing.T) {
	for _, tc := range []struct{ lane, members, distribution string }{
		{"legacy", "roster", ""},
		{"split", "roster", "inspection"},
		{"mixed", "roster+inspection", "inspection"},
		{"native", "inspection", "inspection"},
	} {
		t.Run(tc.lane, func(t *testing.T) {
			ctx := queryMembersHMC402(t, "io_groups")
			ctx.AgentName, ctx.Stage = types.AgentExplorer, types.StageExplore
			bus := types.ToolBusContext(ctx, types.AgentExplorer)
			choices := tool.RuntimeMemberSetChoices(bus)
			if len(choices) != 1 || choices[0].View != types.RuntimeMeasurementMembers {
				t.Fatalf("expected group roster: %+v", choices)
			}
			dist := choices[0]
			dist.View = types.RuntimeMeasurementDistribution
			p := map[string]any{"confidence": "high", "reason": "Measurement review complete", "result_kind": "resolved"}
			if tc.lane != "native" {
				p["runtime_measurement_member_sets"] = choices
			} else {
				ctx.AnalysisIR.RequestModel.Predicates.HasPerMemberTable = false
				ctx.Mutable.SetRequestModel(ctx.AnalysisIR.RequestModel)
				bus = types.ToolBusContext(ctx, types.AgentExplorer)
			}
			if tc.lane != "legacy" {
				rs := []types.AnswerRuntimeMeasurementReceipt{dist}
				if tc.lane != "split" {
					rs = append(rs, choices[0])
				}
				p["native_fact_handoff"] = map[string]any{"runtime_measurements": rs, "interpretation_role": "independent_analysis", "interpretation": ""}
			}
			emit := &tool.EmitInvestigationComplete{}
			schema := (&explorerEvaluator{}).FilterToolSchemas(ctx, []llm.ToolSchema{{Name: emit.Name(), Description: emit.Description(), Parameters: emit.Parameters()}})[0]
			if strings.Count(schema.Description, types.IOGroupInterpretationTeaching) != 1 || !strings.Contains(schema.Description, "subtotal_matches") {
				t.Error("missing shared interpretation boundary in current schema")
			}
			if n := strings.Count(schema.Description, fmt.Sprintf(`observation_id=%q view=%q subtotal_matches={"4":[0,2]}`, dist.ObservationID, dist.View)); n != 1 {
				t.Errorf("expected one subtotal navigation in Explorer, got %d", n)
			}
			raw, _ := json.Marshal(p)
			if err := toolparam.Validate(raw, schema.Parameters); err != nil {
				t.Fatal(err)
			}
			r, err := emit.Execute(bus, raw)
			if err != nil || !r.Success || !ctx.Mutable.IsInvestigationComplete() {
				t.Fatalf("public completion: %v %s", err, r.Summary)
			}
			ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
			before := string(hmc218CausalProjection(t, ctx))
			msg := dependencyObservationMessages(t, ctx.ShallowClone())
			if strings.Count(msg, types.IOGroupInterpretationTeaching) != 1 || before != string(hmc218CausalProjection(t, ctx)) {
				t.Fatal("repeated guidance or changed causal projection")
			}
			if tc.lane == "legacy" && (ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil || strings.Contains(msg, "native_reference_status=current_exact_rows")) {
				t.Fatal("legacy roster acquired native row evidence")
			}
			if strings.Contains(msg, "Selected during investigation for a requested member set:") {
				t.Fatal("group selection was repeated outside the inline selector")
			}
			for _, check := range []struct {
				view        types.RuntimeMeasurementView
				role, scope string
			}{
				{choices[0].View, tc.members, "detail_indices=0..3; subtotal_indices=none"},
				{dist.View, tc.distribution, `detail_indices=0..3; subtotal_indices=4; subtotal_matches={"4":[0,2]}`},
			} {
				prefix := fmt.Sprintf("- observation_id=%q view=%q label=", choices[0].ObservationID, check.view)
				n := 0
				for _, line := range strings.Split(msg, "\n") {
					if !strings.HasPrefix(line, prefix) {
						continue
					}
					n++
					if !strings.Contains(line, check.scope) || strings.Contains(line, "checked_as=") != (check.role != "") || check.role != "" && !strings.Contains(line, "checked_as="+check.role+";") {
						t.Errorf("%s wants %q %q, got %.400s", tc.lane, check.scope, check.role, line)
					}
				}
				if n != 1 {
					t.Errorf("expected one offer for %s; got %d", check.view, n)
				}
			}
		})
	}
}

func TestHMC405SubtotalNavigationLimits(t *testing.T) {
	ctx := queryMembersHMC402(t, "io_groups")
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	r := tool.RuntimeMemberSetChoices(types.ToolBusContext(ctx, types.AgentExplorer))[0]
	r.View = types.RuntimeMeasurementDistribution
	if !types.BindRuntimeMeasurementReceipt(&r, contract) || !r.IsBound() {
		t.Fatal("expected native distribution")
	}
	table := *r.BoundTable
	scope, ok := investigationNativeTableContext(table)
	if !ok {
		t.Fatal("expected current native table")
	}
	rows := []explorerNativeRowChoice{{table: &table, scope: scope}}
	for _, hidden := range []int{0, len(table.Rows) - 1} {
		if hint := explorerGroupLegend(rows, []int{hidden}, nativePresentationNavigationByteLimit); hint != "" {
			t.Errorf("an address range with only %d rows visible supplied a full map: %s", hidden, hint)
		}
	}
	encode := func(limit int) (string, string) {
		teaching := types.IOGroupInterpretationTeaching
		item := explorerNativeRowItemsWithScope(map[string]json.RawMessage{}, rows, limit, &teaching)
		return string(item), teaching
	}
	full, guide := encode(nativePresentationNavigationByteLimit)
	small, noRoom := encode(len(full))
	if !strings.Contains(guide, "subtotal_matches") || strings.Contains(noRoom, "subtotal_matches") || full != small ||
		!strings.Contains(small, "detail_rows") || !strings.Contains(small, "row_notes_by_zero_based_index") {
		t.Fatalf("spare bytes consumed notes or addresses: full=%d small=%d", len(full), len(small))
	}
	if got := investigationGroupNavigation(table, len(table.Rows)-1, ""); !strings.Contains(got, "subtotal_indices=4") || strings.Contains(got, "subtotal_matches") {
		t.Errorf("omitted rows changed retained range or yielded details: %s", got)
	}
	for _, change := range []func(*types.RuntimeMeasurementTable){
		func(r *types.RuntimeMeasurementTable) { r.Rows[0][r.Grouping.DetailBy["device"]] = "another" },
		func(r *types.RuntimeMeasurementTable) { delete(r.Grouping.SubtotalBy, "endpoint_family") },
		func(r *types.RuntimeMeasurementTable) { r.View = types.RuntimeMeasurementMembers },
	} {
		other := table.Clone()
		change(&other)
		if got := investigationGroupNavigation(other, len(other.Rows), "inspection"); got != "" {
			t.Errorf("detached table got producer navigation: %s", got)
		}
	}
}
