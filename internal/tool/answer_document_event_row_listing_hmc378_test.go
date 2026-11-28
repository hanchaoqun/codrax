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
// retained row or counts them with group_by. The decision is the request's
// typed input; before it is made, and when the request lists the rows, the
// schemas offer the rows as before. Validation reads the same schema, so a
// submitted row id is refused exactly where no message showed it.
func TestAnswerSchemasOfferEventRowIDsOnlyToARequestThatListsThem(t *testing.T) {
	ctx, record := eventDisplayPublicContext236(t)
	for _, tc := range []struct {
		listing  types.FinalizerEventRowListing
		rowsOpen bool
	}{
		{types.FinalizerEventRowsUndecided, true},
		{types.FinalizerEventRowsListed, true},
		{types.FinalizerEventRowsNotListed, false},
	} {
		ctx.Mutable.SetFinalizerEventRowListing(tc.listing)
		view := types.BuildAnswerSemanticViewForBusContext(ctx)
		view.RequiredBlocks = []types.BlockRequirement{{Kind: types.BlockSummary, Required: true}}
		view.OptionalBlocks = []types.BlockRequirement{{Kind: types.BlockTable}}
		if view.RuntimeMeasurementContract.EventRowsListed() != tc.rowsOpen {
			t.Fatalf("listing %v: the contract compiled for the request says rows listed=%v", tc.listing, view.RuntimeMeasurementContract.EventRowsListed())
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
			if err := validate(map[string]any{"row_ids": []string{"event-2"}, "field_keys": []string{"jank.appid"}}); (err == nil) != tc.rowsOpen {
				t.Fatalf("listing %v patch=%v: a selector naming a row id accepted=%v (%v)", tc.listing, patch, err == nil, err)
			}
			for _, selection := range []map[string]any{{"field_keys": []string{"jank.appid"}}, {"group_by": []string{"jank.appid"}}, {}} {
				if err := validate(selection); err != nil {
					t.Fatalf("listing %v patch=%v: a selector without row ids must stay valid: %+v: %v", tc.listing, patch, selection, err)
				}
			}
			if strings.Contains(string(schema), `"event-2"`) != tc.rowsOpen {
				t.Fatalf("listing %v patch=%v: the schema offers the row ids=%v", tc.listing, patch, !tc.rowsOpen)
			}
		}
	}
	// A cloned contract keeps the decision.
	ctx.Mutable.SetFinalizerEventRowListing(types.FinalizerEventRowsNotListed)
	if view := types.BuildAnswerSemanticViewForBusContext(ctx); view.RuntimeMeasurementContract.Clone().EventRowsListed() {
		t.Fatal("a cloned contract lost the request's decision")
	}
}
