package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

// An answer request that leaves its event inventory preview out lists no
// selector row id of a native event table, so its answer schemas, full and
// patch, accept event_selection.row_ids only empty: a selector selects every
// retained row or counts them with group_by. One that publishes the preview
// lists, per table, the ids of the rows the preview shows, and the schemas
// offer that table only those, keyed by its observation id. The decision is
// the request's typed input; before it is made the schemas offer every row
// as before. Validation reads the same schema, so a submitted row id is
// refused exactly where no message showed it.
func TestAnswerSchemasOfferEventRowIDsOnlyToARequestThatListsThem(t *testing.T) {
	ctx, record := eventDisplayPublicContext236(t)
	for _, tc := range []struct {
		name               string
		listing            types.FinalizerEventRowListing
		listed             map[string][]string
		rowsOpen           bool
		firstOpen, secOpen bool
	}{
		{"undecided", types.FinalizerEventRowsUndecided, nil, true, true, true},
		{"listed, both rows", types.FinalizerEventRowsListed, map[string][]string{record.ID: {"event-1", "event-2"}}, true, true, true},
		{"listed, first row only", types.FinalizerEventRowsListed, map[string][]string{record.ID: {"event-1"}}, true, true, false},
		{"listed for another table", types.FinalizerEventRowsListed, map[string][]string{record.ID + "-other": {"event-1", "event-2"}}, true, false, false},
		{"not listed", types.FinalizerEventRowsNotListed, map[string][]string{record.ID: {"event-1", "event-2"}}, false, false, false},
	} {
		ctx.Mutable.SetFinalizerEventRowListing(tc.listing, tc.listed)
		view := types.BuildAnswerSemanticViewForBusContext(ctx)
		view.RequiredBlocks = []types.BlockRequirement{{Kind: types.BlockSummary, Required: true}}
		view.OptionalBlocks = []types.BlockRequirement{{Kind: types.BlockTable}}
		if view.RuntimeMeasurementContract.EventRowsListed() != tc.rowsOpen {
			t.Fatalf("%s: the contract compiled for the request says rows listed=%v", tc.name, view.RuntimeMeasurementContract.EventRowsListed())
		}
		for _, patch := range []bool{false, true} {
			schema, key := BuildAnswerDocumentParametersFor(view), "blocks"
			if patch {
				schema, key = BuildAnswerDocumentPatchParametersFor(view), "replace_blocks"
			}
			validate := func(selection map[string]any) error {
				raw, _ := json.Marshal(map[string]any{key: []any{eventBlock236("facts", "table", record.ID, selection)}})
				return toolparam.Validate(raw, schema)
			}
			for row, open := range map[string]bool{"event-1": tc.firstOpen, "event-2": tc.secOpen} {
				if err := validate(map[string]any{"row_ids": []string{row}, "field_keys": []string{"jank.appid"}}); (err == nil) != open {
					t.Fatalf("%s patch=%v: a selector naming %s accepted=%v (%v)", tc.name, patch, row, err == nil, err)
				}
				if strings.Contains(string(schema), `"`+row+`"`) != open {
					t.Fatalf("%s patch=%v: the schema offers %s=%v", tc.name, patch, row, !open)
				}
			}
			for _, selection := range []map[string]any{{"field_keys": []string{"jank.appid"}}, {"group_by": []string{"jank.appid"}}, {}} {
				if err := validate(selection); err != nil {
					t.Fatalf("%s patch=%v: a selector without row ids must stay valid: %+v: %v", tc.name, patch, selection, err)
				}
			}
			closedEmpty := strings.Contains(string(schema), `"row_ids":{"description":"JSON array of published string identifiers (for example []), never an item/items wrapper object.","maxItems":0,"type":"array"}`)
			if closedEmpty != (!tc.firstOpen && !tc.secOpen) {
				t.Fatalf("%s patch=%v: the closed empty row_ids form=%v", tc.name, patch, closedEmpty)
			}
		}
	}
	// A cloned contract keeps the decision and the rows listed per table.
	ctx.Mutable.SetFinalizerEventRowListing(types.FinalizerEventRowsNotListed, nil)
	if view := types.BuildAnswerSemanticViewForBusContext(ctx); view.RuntimeMeasurementContract.Clone().EventRowsListed() {
		t.Fatal("a cloned contract lost the request's decision")
	}
	ctx.Mutable.SetFinalizerEventRowListing(types.FinalizerEventRowsListed, map[string][]string{record.ID: {"event-1"}})
	if clone := types.BuildAnswerSemanticViewForBusContext(ctx).RuntimeMeasurementContract.Clone(); !clone.EventRowListed(record.ID, "event-1") || clone.EventRowListed(record.ID, "event-2") {
		t.Fatal("a cloned contract lost the rows the request lists per table")
	}
	// The listed rows are the request's own: a later decision replaces them,
	// and a caller's slice changed afterwards changes nothing.
	rows := []string{"event-2"}
	ctx.Mutable.SetFinalizerEventRowListing(types.FinalizerEventRowsListed, map[string][]string{record.ID: rows})
	rows[0] = "event-1"
	if contract := types.BuildAnswerSemanticViewForBusContext(ctx).RuntimeMeasurementContract; contract.EventRowListed(record.ID, "event-1") || !contract.EventRowListed(record.ID, "event-2") {
		t.Fatal("the decision does not keep the rows it was given")
	}
}
