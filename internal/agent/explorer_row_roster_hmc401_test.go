package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC401ExplorerRowRoster(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	raw := captureExplorerNativeReferenceItems(t, ctx)
	choices := tool.NativeFactHandoffChoices(types.ToolBusContext(ctx, types.AgentExplorer))
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	var items struct {
		Description string
		Branches    []struct {
			Description string
			Properties  map[string]struct {
				Enum  []string
				Items struct{ Maximum *int }
			}
		} `json:"oneOf"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	t.Logf("choices=%d branches=%d bytes=%d", len(choices), len(items.Branches), len(raw))
	if len(raw) > nativePresentationNavigationByteLimit || len(choices) != 29 || len(items.Branches) != len(choices) {
		t.Fatal("incomplete current roster or exceeded navigation budget")
	}
	var scopes map[string]investigationNativeReferenceContext
	start := strings.IndexByte(items.Description, '{')
	if start < 0 || json.Unmarshal([]byte(items.Description[start:]), &scopes) != nil || len(scopes) == 0 {
		t.Fatal("missing shared description legend")
	}
	var late types.AnswerRuntimeMeasurementReceipt
	var maxRow int
	for i, r := range choices {
		if !types.BindRuntimeMeasurementReceipt(&r, contract) || r.BoundTable == nil || len(r.BoundTable.Rows) == 0 {
			t.Fatal("fixture no longer has valid current rows")
		}
		b := items.Branches[i]
		p := b.Properties
		id, view := p["observation_id"].Enum, p["view"].Enum
		max := p["row_indices"].Items.Maximum
		if len(p) != 3 || len(id) != 1 || id[0] != r.ObservationID || len(view) != 1 || view[0] != string(r.View) || max == nil || *max != len(r.BoundTable.Rows)-1 {
			t.Fatalf("wrong address or row bound for %s/%s", r.ObservationID, r.View)
		}
		var desc struct {
			investigationNativeReferenceContext
			ColumnScope string `json:"column_scope"`
		}
		if err := json.Unmarshal([]byte(b.Description), &desc); err != nil {
			t.Fatal(err)
		}
		got := desc.investigationNativeReferenceContext
		if desc.ColumnScope != "" {
			got = scopes[desc.ColumnScope]
			got.Label = desc.Label
			if set := r.BoundTable.MemberSet; set != nil && !reflect.DeepEqual(desc.ParentGroup, set.ParentGroup) {
				t.Fatal("lost branch-specific group")
			}
			late, maxRow = choices[i], *max
		}
		want, ok := investigationNativeTableContext(*r.BoundTable)
		want.requireCitedRows = false // private execution policy, not part of the description
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("scope/units mismatch for %s/%s: %+v vs %+v", r.ObservationID, r.View, got, want)
		}
	}
	// The last table must be usable on the actual wire. A legend entry does
	// not expand its native row bounds or become a new way to address it.
	if late.ObservationID != choices[len(choices)-1].ObservationID || late.View != choices[len(choices)-1].View {
		t.Fatal("missing late shared view")
	}
	submit := func(row int) types.ToolResult {
		return hmc303Complete(t, ctx, late, map[string]any{"observation_id": late.ObservationID, "view": late.View, "row_indices": []int{row}})
	}
	if submit(maxRow + 1).Success {
		t.Fatal("out-of-range row accepted")
	}
	if r := submit(maxRow); !r.Success {
		t.Fatal(r.Summary)
	}
	if !types.InvestigationNativeRowReferencesCurrent(ctx.Mutable.AcceptedInvestigationNativeFactHandoff(), contract) || string(hmc218CausalProjection(t, ctx)) != before {
		t.Fatal("bad native binding or changed causal projection")
	}
}

func TestHMC401ExplorerRowLegendIsolation(t *testing.T) {
	rows := make([]explorerNativeRowChoice, 6)
	for i := range rows {
		rows[i] = explorerNativeRowChoice{
			table: &types.RuntimeMeasurementTable{ObservationID: "id", View: types.RuntimeMeasurementSummary, Rows: [][]string{{"1"}}},
			scope: investigationNativeReferenceContext{Label: "a", Columns: []string{"events"}, OriginalSource: "input", QueryWindow: "[1,2)", UseLimit: strings.Repeat("paired events only; ", 22)},
		}
	}
	rows[1].scope.Label = "b"
	rows[2].scope.OriginalSource = "another"
	rows[3].scope.QueryWindow = "[1,2]"
	rows[4].scope.UseLimit = "another"
	rows[5].scope.Columns = []string{"duration"}
	shared, legend := explorerSharedRowScopes(rows)
	if legend == "" || shared[0].columnScope == "" || shared[1].columnScope != shared[0].columnScope {
		t.Fatal("repeated ruler not shared")
	}
	for _, row := range shared[2:] {
		if row.columnScope != "" {
			t.Fatal("different source, window, limits or units shared")
		}
	}
	// A failed compact candidate must not leave orphaned legend keys.
	raw := explorerNativeRowItems(make(map[string]json.RawMessage), rows, 900)
	var fallback struct {
		Description string
		Branches    []struct{ Description string } `json:"oneOf"`
	}
	if json.Unmarshal(raw, &fallback) != nil || len(raw) > 900 || fallback.Description != "" || len(fallback.Branches) == 0 || strings.Contains(string(raw), "column_scope") {
		t.Fatal("orphaned compact reference or missing complete-branch fallback")
	}
}
