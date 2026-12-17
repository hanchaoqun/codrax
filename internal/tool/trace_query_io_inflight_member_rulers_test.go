package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestIOInFlightMemberResidenceRulerBoundaries(t *testing.T) {
	const start = "io-40 (40) [003] .... %s: block_rq_issue: 8,0 R 4096 () 8 + 8 [io]\n"
	const done = "irq-2 (2) [003] .... %s: block_rq_complete: 8,0 R () 8 + 8 [0]\n"
	pair := func(a, b string) string { return fmt.Sprintf(start+done, a, b) }
	const scsi = "io-40 (90) [003] .... 1.001000: scsi_dispatch_cmd_start: dev=12,80 op=read bytes=4096\n" +
		"io-40 (90) [003] .... 1.009000: scsi_dispatch_cmd_done: dev=12,80 op=read bytes=4096\n"
	const fullColumn = "Full request residence (ms)"
	for _, tc := range []struct {
		name, body    string
		start, end    float64
		line1, line2  int
		clipped, full string
	}{
		{"zero_clock_and_duration", pair("0.000000", "0.000000"), 0, .010, 0, 0, "0", "0"},
		{"zero_origin_carry_in", pair("0.000000", "0.006000"), .001, .004, 0, 0, "3", "6"},
		{"line_selection_has_no_time_denominator", pair("1.001000", "1.005000"), 1, 1.010, 1, 2, "unavailable", "4"},
		{"other_endpoint_family_both_outside", scsi, 1.003, 1.005, 0, 0, "2", "8"},
		{"no_completion", fmt.Sprintf(start, "1.001000"), 1, 1.010, 0, 0, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, stats, obs, _ := ioInFlightPrecisionPublicQuery(t, tc.body, tc.start, tc.end, tc.line1, tc.line2)
			contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInput{ToolResults: []types.ToolResult{res}})
			r := types.AnswerRuntimeMeasurementReceipt{ObservationID: obs.ID, View: types.RuntimeMeasurementMembers}
			selection, ok := types.BindInvestigationNativeFactHandoff(&types.InvestigationNativeFactHandoff{RuntimeMeasurements: []types.AnswerRuntimeMeasurementReceipt{r}}, contract)
			if !ok || len(selection) != 1 || selection[0].BoundTable == nil {
				t.Fatal("current investigation did not bind the original member selection")
			}
			table := selection[0].BoundTable
			col := slices.Index(table.Columns, fullColumn)
			group := stats.Groups[0]
			if tc.full == "" {
				if col != -1 || len(table.Rows) != 0 || len(group.Members) != 0 || group.AcceptedPairCount != 0 || group.IssueCount != 1 {
					t.Fatalf("unknown residence invented for unpaired start: %+v / %+v", group, table)
				}
				return
			}
			if len(group.Members) != 1 || group.Members[0].FullResidenceMs == nil || col != 8 || len(table.Rows) != 1 ||
				table.Rows[0][7] != tc.clipped || table.Rows[0][col] != tc.full {
				t.Fatalf("physical member and public table do not keep both rulers: %+v / %+v", group.Members, table)
			}
			doc := types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "pair", Kind: types.BlockTable, RuntimeMeasurement: &selection[0]}}}
			shown := render.RenderAnswerDocument(&doc, "en")
			if !strings.Contains(shown, fullColumn) || !strings.Contains(shown, "| "+tc.clipped+" | "+tc.full+" |") {
				t.Fatalf("published table did not render the selected member's two measures: %s", shown)
			}
		})
	}
	t.Run("old_or_missing_fields_never_mint_full_measure", func(t *testing.T) {
		// In an older/mixed payload Go's zero-value clocks cannot distinguish
		// an absent key from a real epoch. Only the producer's optional measure
		// distinguishes a measured 0 from unavailable.
		var group tracequery.IOInFlightGroup
		raw := `{"source_path":"trace","accepted_pair_count":2,"members":[{"id":"a","source_path":"trace","issue_local_line":1,"complete_local_line":2,"actual_end_ts":0.003},{"id":"b","source_path":"trace","issue_local_line":3,"complete_local_line":4,"actual_start_ts":0,"actual_end_ts":0,"full_residence_ms":0}]}`
		if err := json.Unmarshal([]byte(raw), &group); err != nil {
			t.Fatal(err)
		}
		obs := types.ObservationRecord{ID: "obs", SourceRef: types.ObservationSourceRef{Path: "trace"}}
		getTable := func() types.RuntimeMeasurementTable {
			note := traceQueryIOInFlightReceipt(obs, &tracequery.IOInFlightStats{GroupCount: 1}, group)
			var p types.RuntimeMeasurementPublication
			if err := json.Unmarshal([]byte(strings.TrimPrefix(note, types.TraceNoteKeyRuntimeMeasurement+"=")), &p); err != nil {
				t.Fatal(err)
			}
			for _, table := range p.Tables {
				if table.View == types.RuntimeMeasurementMembers {
					return table
				}
			}
			t.Fatal("missing members view")
			return types.RuntimeMeasurementTable{}
		}
		mixed := getTable()
		if len(mixed.Columns) != 9 || mixed.Rows[0][8] != "unavailable" || mixed.Rows[1][8] != "0" {
			t.Fatalf("missing measurements borrowed default clocks: %+v", mixed)
		}
		group.Members[1].FullResidenceMs = nil
		if legacy := getTable(); len(legacy.Columns) != 8 || len(legacy.Rows[0]) != 8 {
			t.Fatalf("unmeasured legacy member shape changed: %+v", legacy)
		}
	})
}
